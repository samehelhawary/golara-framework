package image

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
)

// Transformation is one step of an image pipeline. The built-in steps are
// the types below; an application adds its own by defining a type with a
// TransformationName method and registering a driver handler for it with
// TransformUsing.
type Transformation interface {
	// TransformationName names the step in errors.
	TransformationName() string
}

// Dominant is the background value that means "the image's dominant
// colour" for Contain and Rotate.
const Dominant = "dominant"

// Cover resizes and crops the image to fill exactly Width × Height.
type Cover struct{ Width, Height int }

// Contain fits the image inside Width × Height and pads it to that size
// with Background ("" for the driver's default, a hex colour or Dominant).
type Contain struct {
	Width, Height int
	Background    string
}

// Crop cuts a Width × Height region whose top-left corner is X, Y.
type Crop struct{ Width, Height, X, Y int }

// Resize resizes to Width × Height without keeping the aspect ratio; a
// zero dimension keeps the current one.
type Resize struct{ Width, Height int }

// Rotate rotates clockwise by Angle degrees, filling uncovered corners
// with Background ("" for the driver's default, a hex colour or Dominant).
type Rotate struct {
	Angle      float64
	Background string
}

// Scale scales down to fit inside Width × Height keeping the aspect ratio,
// never upscaling; a zero dimension is unconstrained.
type Scale struct{ Width, Height int }

// Orient applies the EXIF orientation.
type Orient struct{}

// Blur blurs by Amount (0–100).
type Blur struct{ Amount int }

// Grayscale converts to grayscale.
type Grayscale struct{}

// Sharpen sharpens by Amount (0–100).
type Sharpen struct{ Amount int }

// FlipVertically mirrors top to bottom.
type FlipVertically struct{}

// FlipHorizontally mirrors left to right.
type FlipHorizontally struct{}

// Brightness changes the brightness by Amount (-100–100). A Golara
// addition.
type Brightness struct{ Amount int }

// Contrast changes the contrast by Amount (-100–100). A Golara addition.
type Contrast struct{ Amount int }

// TransformationName implements Transformation.
func (Cover) TransformationName() string { return "cover" }

// TransformationName implements Transformation.
func (Contain) TransformationName() string { return "contain" }

// TransformationName implements Transformation.
func (Crop) TransformationName() string { return "crop" }

// TransformationName implements Transformation.
func (Resize) TransformationName() string { return "resize" }

// TransformationName implements Transformation.
func (Rotate) TransformationName() string { return "rotate" }

// TransformationName implements Transformation.
func (Scale) TransformationName() string { return "scale" }

// TransformationName implements Transformation.
func (Orient) TransformationName() string { return "orient" }

// TransformationName implements Transformation.
func (Blur) TransformationName() string { return "blur" }

// TransformationName implements Transformation.
func (Grayscale) TransformationName() string { return "grayscale" }

// TransformationName implements Transformation.
func (Sharpen) TransformationName() string { return "sharpen" }

// TransformationName implements Transformation.
func (FlipVertically) TransformationName() string { return "flip-vertically" }

// TransformationName implements Transformation.
func (FlipHorizontally) TransformationName() string { return "flip-horizontally" }

// TransformationName implements Transformation.
func (Brightness) TransformationName() string { return "brightness" }

// TransformationName implements Transformation.
func (Contrast) TransformationName() string { return "contrast" }

// Output holds the output options (ImageOutputOptions). A zero Format keeps
// the input's format; a zero Quality means DefaultQuality.
type Output struct {
	Format  Format
	Quality int
}

// HasChanges reports whether any output option is set.
func (o Output) HasChanges() bool { return o.Format != "" || o.Quality != 0 }

// QualityOrDefault returns Quality, or DefaultQuality when unset.
func (o Output) QualityOrDefault() int {
	if o.Quality == 0 {
		return DefaultQuality
	}
	return o.Quality
}

// Pipeline is the ordered transformations and output options a driver
// applies (ImagePipeline).
type Pipeline struct {
	Transformations []Transformation
	Output          Output
}

// HasChanges reports whether the pipeline would change the image.
func (p Pipeline) HasChanges() bool {
	return len(p.Transformations) > 0 || p.Output.HasChanges()
}

func (p Pipeline) clone() Pipeline {
	return Pipeline{Transformations: slices.Clone(p.Transformations), Output: p.Output}
}

// Handler is a custom driver handler for a transformation: Matches selects
// the steps it handles and Apply runs one on the driver's native image
// (image.Image for the pure driver).
type Handler struct {
	Matches func(Transformation) bool
	Apply   func(ctx context.Context, img any, t Transformation) (any, error)
}

// Handle builds a Handler for the transformation type T on a driver whose
// native image type is I — image.Image (the standard library's) for the
// pure driver.
func Handle[T Transformation, I any](fn func(ctx context.Context, img I, t T) (I, error)) Handler {
	return Handler{
		Matches: func(t Transformation) bool { _, ok := t.(T); return ok },
		Apply: func(ctx context.Context, img any, t Transformation) (any, error) {
			native, ok := img.(I)
			if !ok {
				return nil, fmt.Errorf("%w: handler for [%s] expects %T, the driver gives %T", ErrUnsupportedTransformation, t.TransformationName(), *new(I), img)
			}
			return fn(ctx, native, t.(T))
		},
	}
}

// Handlers is a list of custom handlers a driver consults before its
// built-in steps; drivers embed it. It is safe for concurrent use.
type Handlers struct {
	mu   sync.Mutex
	list atomic.Pointer[[]Handler]
}

// TransformUsing registers h; a later registration for the same type wins.
func (hs *Handlers) TransformUsing(h Handler) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	var next []Handler
	if cur := hs.list.Load(); cur != nil {
		next = slices.Clone(*cur)
	}
	next = append(next, h)
	hs.list.Store(&next)
}

// For returns the handler for t, if any.
func (hs *Handlers) For(t Transformation) (Handler, bool) {
	cur := hs.list.Load()
	if cur == nil {
		return Handler{}, false
	}
	for i := len(*cur) - 1; i >= 0; i-- {
		if (*cur)[i].Matches(t) {
			return (*cur)[i], true
		}
	}
	return Handler{}, false
}
