package image

import "context"

// Driver processes images (Contracts\Image\Driver).
type Driver interface {
	// Process applies the pipeline to the encoded image and returns the
	// encoded result.
	Process(ctx context.Context, contents []byte, p Pipeline) ([]byte, error)
	// Dimensions decodes the image's width and height.
	Dimensions(ctx context.Context, contents []byte) (width, height int, err error)
	// DominantColor returns the image's average colour as "#rrggbb".
	DominantColor(ctx context.Context, contents []byte) (string, error)
	// TransformUsing registers a custom transformation handler.
	TransformUsing(h Handler)
}
