package image

import (
	"github.com/samehelhawary/golara-framework/http"
)

// FromRequest is the image uploaded under key (the source framework's
// $request->image()): http.ErrNoFile when the request has none.
func (m *Manager) FromRequest(c *http.Ctx, key string) (*Image, error) {
	f, err := c.FormFile(key)
	if err != nil {
		return nil, err
	}
	return m.FromUpload(f), nil
}

// FromRequest is Manager.FromRequest on the default manager.
func FromRequest(c *http.Ctx, key string) (*Image, error) { return Default().FromRequest(c, key) }
