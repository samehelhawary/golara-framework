package foundation

import (
	"context"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/image"
)

// Images returns the application's image manager: the source
// framework's Image facade.
//
//	img, err := image.FromRequest(c, "avatar")
//	path, err := img.Cover(400, 400).ToWebp().Store(ctx, "avatars")
func (a *App) Images() *image.Manager { return a.images }

// defaultImagesConfig is the images configuration: the default driver
// ("pure", where the source framework has "gd"; contrib/vips registers
// "vips") and the Go addition max_pixels.
func defaultImagesConfig(e *env.Env) map[string]any {
	return map[string]any{
		"default":    e.String("IMAGE_DRIVER", image.DefaultDriver),
		"max_pixels": e.Int("IMAGE_MAX_PIXELS", 0),
	}
}

// registerImages builds the image manager over the app's disks and makes
// it the package default.
func (a *App) registerImages() {
	a.images = image.NewManager(image.Options{
		Default:   config.Get(a.config, "images.default", image.DefaultDriver),
		MaxPixels: int64(config.Get(a.config, "images.max_pixels", 0)),
		Disks: func(ctx context.Context, name string) (image.Disk, error) {
			var names []string
			if name != "" {
				names = append(names, name)
			}
			d, err := a.storage.Disk(names...)
			if err != nil {
				return nil, err
			}
			return imageDisk{d}, nil
		},
	})
	image.SetDefault(a.images)
	container.Instance(a.container, a.images)
}

// imageDisk adapts a filesystem disk to image.Disk: a public write gets
// the public visibility, others the disk's default (the source's
// put($path, $content, $public ? 'public' : [])).
type imageDisk struct{ a *filesystem.Adapter }

func (d imageDisk) Get(ctx context.Context, path string) ([]byte, error) { return d.a.Get(ctx, path) }

func (d imageDisk) Write(ctx context.Context, path string, data []byte, public bool) error {
	var opts []filesystem.PutOption
	if public {
		opts = append(opts, filesystem.WithVisibility(filesystem.Public))
	}
	return d.a.PutBytes(ctx, path, data, opts...)
}
