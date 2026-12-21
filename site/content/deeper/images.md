# Images

The `image` package resizes, crops and converts images: avatars from uploads, thumbnails of stored files, smaller formats for the web. An image is a chain of steps over a source. Nothing is read or decoded until you ask for the result, and each step returns a new image, so several variants can be made from one source.

## The smallest example

A handler that turns an uploaded file into a square avatar on the `public` disk:

```go
func updateAvatar(c *http.Ctx) error {
	img, err := image.FromRequest(c, "avatar")
	if err != nil {
		return err // http.ErrNoFile when nothing was uploaded
	}

	path, err := img.Orient().Cover(400, 400).ToJpg().Quality(80).Store(c, "avatars", "public")
	if err != nil {
		return err
	}
	return c.JSON(200, map[string]string{"path": path})
}
```

`Store` writes the result under a random name with the right extension and returns the path, here `avatars/<40 characters>.jpg`.

`FromRequest` does not check that the file is an image. [Validate](../basics/validation.md) the upload first (`image`, `mimes`, `dimensions`, `max`); a file that cannot be decoded fails at the output step.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `IMAGE_DRIVER` | `pure` | The default driver (`images.default`) |
| `IMAGE_MAX_PIXELS` | `0` | The largest image the driver decodes, in pixels (`images.max_pixels`); 0 means 100 million, a negative value disables the check |

The pixel limit protects against decompression bombs: small files that decode into huge images. An image over the limit is refused with `image.ErrTooLarge` before its pixels are decoded.

`app.Images()` returns the application's image manager. The package functions (`image.FromRequest`, `image.FromPath`, ...) use it.

## Reading an image

| Function | Source |
|---|---|
| `image.FromRequest(c, "avatar")` | The file uploaded under a form key |
| `image.FromUpload(file)` | An `*http.UploadedFile`, from `c.FormFile` |
| `image.FromStorage("photos/1.jpg", "s3")` | A file of a [filesystem disk](filesystem.md); the default disk when the name is left out |
| `image.FromPath("/tmp/photo.jpg")` | A local file |
| `image.FromBytes(b)` | Encoded bytes |
| `image.FromBase64(s)` | Base64-encoded bytes |
| `image.FromURL("https://example.com/a.png")` | A URL, fetched with the [HTTP client](http-client.md) |
| `image.Read(r)` | An `io.Reader` |

All of them are lazy: the source is read when the first output method runs, and at most once, even when several variants come from it. Only `FromRequest` returns an error at once, because it looks for the upload.

## Operations

Each method returns a new `*image.Image` with one more step. Steps run in the order they were added.

| Method | Effect |
|---|---|
| `Resize(w, h)` | Resizes to exactly `w` × `h`, without keeping the aspect ratio. A dimension of 0 keeps the current one |
| `Scale(w, h)` | Scales down to fit inside `w` × `h`, keeping the aspect ratio. Never enlarges. A dimension of 0 is unconstrained |
| `Cover(w, h)` | Resizes and crops to fill exactly `w` × `h` |
| `Contain(w, h, background...)` | Fits inside `w` × `h` and pads to that size |
| `Crop(w, h, x, y)` | Cuts a `w` × `h` region whose top-left corner is `x`, `y` |
| `Rotate(angle, background...)` | Rotates clockwise by `angle` degrees |
| `Orient()` | Applies the EXIF orientation, so photos from phones are upright |
| `FlipVertically()` / `Flip()` | Mirrors top to bottom |
| `FlipHorizontally()` / `Flop()` | Mirrors left to right |
| `Blur(amount...)` | Blurs, 0–100 (5 when left out) |
| `Sharpen(amount...)` | Sharpens, 0–100 (10 when left out) |
| `Grayscale()` | Converts to grayscale |
| `Brightness(amount)`, `Contrast(amount)` | Changes brightness or contrast, -100 to 100 |

A background is a hex colour such as `"#ff0000"`, or `image.Dominant` for the image's average colour; white when left out.

```go
func variants(ctx context.Context) error {
	photo := image.FromStorage("photos/1.jpg")

	thumb := photo.Orient().Cover(200, 200).Sharpen()
	banner := photo.Orient().Contain(1200, 400, image.Dominant)
	preview := photo.Scale(64, 0).Blur(20).ToJpg().Quality(40)

	for name, img := range map[string]*image.Image{"thumb": thumb, "banner": banner, "preview": preview} {
		if _, err := img.StoreAs(ctx, "photos/1", name+".jpg"); err != nil {
			return err
		}
	}
	return nil
}
```

`photo` is read once for the three variants. `When(cond, fn)` and `Unless(cond, fn)` add steps conditionally without breaking the chain:

```go
func resized(img *image.Image, square bool) *image.Image {
	return img.When(square, func(i *image.Image) *image.Image { return i.Cover(300, 300) })
}
```

## Output format and quality

Without a format the image keeps its own. `ToJpg()`, `ToPng()`, `ToGif()`, `ToBmp()`, `ToWebp()`, `ToAvif()`, `ToHeic()` and `ToJxl()` convert it, and `ToFormat(image.PNG)` takes the format as a value. `Quality(q)` sets the quality from 1 to 100; the default is 70. `Optimize()` is `ToWebp()` with the default quality, and `Optimize(image.JPG)` the same for another format. The default `pure` driver cannot write every format; see [Drivers](#drivers).

An image with no steps and no output options is returned as its original bytes.

## Getting the result

Output methods take a context, run the steps once, and cache the result on that `*image.Image`:

```go
func describe(ctx context.Context, img *image.Image) error {
	b, err := img.ToBytes(ctx) // the encoded image; do not modify it
	if err != nil {
		return err
	}
	w, h, err := img.Dimensions(ctx) // of the result
	if err != nil {
		return err
	}
	mime, _ := img.MimeType(ctx)      // "image/jpeg"
	ext, _ := img.Extension(ctx)      // "jpg"
	uri, _ := img.ToDataURI(ctx)      // "data:image/jpeg;base64,..."
	colour, _ := img.DominantColor(ctx) // "#a1b2c3"

	log.Info(ctx, "image", "bytes", len(b), "width", w, "height", h, "mime", mime, "ext", ext, "uri", len(uri), "colour", colour)
	return nil
}
```

`Encode(ctx, w)` writes the result to an `io.Writer`, and `ToBase64` returns it base64-encoded. `Width` and `Height` return one dimension.

To send the result as a response, write its bytes with its content type:

```go
func thumbnail(c *http.Ctx) error {
	img := image.FromStorage("photos/" + c.Param("name")).Scale(300, 300)
	b, err := img.ToBytes(c)
	if err != nil {
		return err
	}
	mime, err := img.MimeType(c)
	if err != nil {
		return err
	}
	return c.Blob(200, mime, b)
}
```

An `*image.Image` is also an `http.Handler` of the standard library (it has a `ServeHTTP` method that does the same), for code that works with `net/http` directly.

## Saving to a disk

| Method | Writes to |
|---|---|
| `Store(ctx, dir, disk...)` | `dir/<random name>.<ext>` |
| `StoreAs(ctx, dir, name, disk...)` | `dir/name`; `dir` may be empty |
| `StorePublicly(ctx, dir, disk...)` | As `Store`, with public visibility |
| `StorePubliclyAs(ctx, dir, name, disk...)` | As `StoreAs`, with public visibility |

Each returns the path on the disk. The disk is one of the application's [filesystem disks](filesystem.md), the default one when no name is given. `HashName(ctx, dir...)` returns the name `Store` would use.

An image cannot be marshalled to JSON: store it and keep the path.

## Errors

A step with invalid arguments does not fail at once, because the builder methods return only the image. The error is recorded and returned by the next output method; `img.Err()` returns it earlier. Errors match these values with `errors.Is`:

| Error | When |
|---|---|
| `image.ErrInvalidArgument` | A step with invalid arguments, such as `Resize(0, 0)` |
| `image.ErrInvalidData` | The source cannot be read |
| `image.ErrUnsupportedFormat` | The driver cannot decode the input or encode the output format |
| `image.ErrUnsupportedTransformation` | The driver has no handler for a step |
| `image.ErrTooLarge` | The image has more pixels than the limit |
| `image.ErrNoDimensions` | The dimensions cannot be determined |

```go
func toWebp(ctx context.Context, img *image.Image) ([]byte, error) {
	b, err := img.ToWebp().ToBytes(ctx)
	if errors.Is(err, image.ErrUnsupportedFormat) {
		return img.ToJpg().ToBytes(ctx) // the pure driver cannot write WebP
	}
	return b, err
}
```

## Drivers

| Driver | Reads | Writes | Needs |
|---|---|---|---|
| `pure` (default) | JPEG, PNG, GIF (first frame), BMP, WebP | JPEG, PNG, GIF, BMP | Nothing: pure Go |
| `vips` | What libvips reads | Also WebP, AVIF, HEIC, JPEG XL | cgo and libvips 8.10 or later |

The `vips` driver is the module `github.com/samehelhawary/golara-framework/contrib/vips`, separate so that applications without it need neither cgo nor libvips. It is compiled only with the `vips` build tag (`go build -tags vips ./...`); without the tag `Register` returns `vips.ErrNotBuilt`. Register it at boot, then select it with `IMAGE_DRIVER=vips`:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/vips"

b.Booting(func(app *foundation.App) error {
	return vips.Register(app.Images(), vips.Options{})
})
```

The `vips` driver is also the faster one for photos. When a chain starts with `Cover`, `Scale` or `Resize`, alone or after `Orient`, it makes that step while it decodes the image: a JPEG is decoded at a fraction of its size instead of in full. A 12-megapixel phone photo becomes a 96-pixel avatar (`Orient().Cover(96, 96)`) in about 65 ms, against about 350 ms with `pure`. As with `pure`, only `Orient` turns a photo upright.

`img.Using("vips")` picks a driver for one image, and `app.Images().Extend(name, factory)` registers a driver of your own, a type that implements `image.Driver`.

### Custom transformations

A transformation is any type with a `TransformationName` method. Register a handler for it on a driver, then add it to an image with `Transform`. The handler receives the driver's own image value: the standard library's `image.Image` for the `pure` driver.

```go
import stdimage "image"

// Halve cuts the image to its left half.
type Halve struct{}

func (Halve) TransformationName() string { return "halve" }

func registerHalve(app *foundation.App) {
	app.Images().TransformUsing(image.DefaultDriver, image.Handle(
		func(ctx context.Context, img stdimage.Image, h Halve) (stdimage.Image, error) {
			b := img.Bounds()
			half := stdimage.NewRGBA(stdimage.Rect(0, 0, b.Dx()/2, b.Dy()))
			for y := 0; y < b.Dy(); y++ {
				for x := 0; x < b.Dx()/2; x++ {
					half.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
				}
			}
			return half, nil
		}))
}

func leftHalf(img *image.Image) *image.Image {
	return img.Transform(Halve{})
}
```

## Testing

The package functions use the application's manager, which stores to the application's disks. With a faked disk (see [Filesystem](filesystem.md#testing)) a test can assert that the image was stored, without writing real files. Outside an application, build a manager yourself:

```go
func TestCover(t *testing.T) {
	m := image.NewManager(image.Options{})
	img := m.FromPath("testdata/photo.jpg").Cover(100, 100)

	w, h, err := img.Dimensions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if w != 100 || h != 100 {
		t.Errorf("got %dx%d", w, h)
	}
}
```

## Related

- [Filesystem](filesystem.md): the disks images are read from and stored to
- [Requests](../basics/requests.md): uploaded files
- [Validation](../basics/validation.md): the `image` and `dimensions` rules

Package reference: [image](https://pkg.go.dev/github.com/samehelhawary/golara-framework/image)
