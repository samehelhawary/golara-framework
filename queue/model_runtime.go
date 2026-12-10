package queue

import (
	"context"
)

// loadModels loads the model references of a ModelLoader job before it
// runs; a missing model then fails the job, or deletes it with
// DeleteWhenMissingModels, as when the source framework unserializes it.
func loadModels(ctx context.Context, h Handler) error {
	if ml, ok := h.(ModelLoader); ok {
		return ml.LoadModels(ctx)
	}
	return nil
}
