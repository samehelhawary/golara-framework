package cache

import (
	"context"
	"time"
)

// The typed helpers encode values with the Repository's Codec (JSON by
// default) once, at this layer: the stores only see bytes.

func decode[T any](r *Repository, b []byte) (T, error) {
	var v T
	err := r.codec.Unmarshal(b, &v)
	return v, err
}

// Get returns the value at key decoded as T; ok is false when the key is
// missing.
func Get[T any](ctx context.Context, r *Repository, key string) (v T, ok bool, err error) {
	b, ok, err := r.Get(ctx, key)
	if err != nil || !ok {
		return v, false, err
	}
	v, err = decode[T](r, b)
	return v, err == nil, err
}

// GetOr returns the value at key decoded as T, or def when it is missing.
func GetOr[T any](ctx context.Context, r *Repository, key string, def T) (T, error) {
	v, ok, err := Get[T](ctx, r, key)
	if err != nil || !ok {
		return def, err
	}
	return v, nil
}

// Many returns the values at keys decoded as T; missing keys are not in
// the map.
func Many[T any](ctx context.Context, r *Repository, keys ...string) (map[string]T, error) {
	raw, err := r.Many(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]T, len(raw))
	for k, b := range raw {
		v, err := decode[T](r, b)
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, nil
}

// Pull returns the value at key decoded as T and removes it.
func Pull[T any](ctx context.Context, r *Repository, key string) (v T, ok bool, err error) {
	b, ok, err := r.Pull(ctx, key)
	if err != nil || !ok {
		return v, false, err
	}
	v, err = decode[T](r, b)
	return v, err == nil, err
}

// Put stores v at key for ttl (see Repository.Put).
func Put[T any](ctx context.Context, r *Repository, key string, v T, ttl time.Duration) error {
	b, err := r.codec.Marshal(v)
	if err != nil {
		return err
	}
	return r.Put(ctx, key, b, ttl)
}

// PutMany stores values for ttl.
func PutMany[T any](ctx context.Context, r *Repository, values map[string]T, ttl time.Duration) error {
	enc := make(map[string][]byte, len(values))
	for k, v := range values {
		b, err := r.codec.Marshal(v)
		if err != nil {
			return err
		}
		enc[k] = b
	}
	return r.PutMany(ctx, enc, ttl)
}

// Add stores v at key when it has no value (see Repository.Add).
func Add[T any](ctx context.Context, r *Repository, key string, v T, ttl time.Duration) (bool, error) {
	b, err := r.codec.Marshal(v)
	if err != nil {
		return false, err
	}
	return r.Add(ctx, key, b, ttl)
}

// Forever stores v at key until it is removed.
func Forever[T any](ctx context.Context, r *Repository, key string, v T) error {
	b, err := r.codec.Marshal(v)
	if err != nil {
		return err
	}
	return r.Forever(ctx, key, b)
}

// typedCompute adapts fn to the byte-level methods: the caller that runs
// fn gets its value back without decoding; the callers that waited for
// it decode the stored bytes.
func typedCompute[T any](r *Repository, fn func(ctx context.Context) (T, error)) (func(ctx context.Context) ([]byte, error), *T, *bool) {
	var (
		val T
		ran bool
	)
	return func(ctx context.Context) ([]byte, error) {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		val, ran = v, true
		return r.codec.Marshal(v)
	}, &val, &ran
}

func typedResult[T any](r *Repository, b []byte, err error, val *T, ran *bool) (T, error) {
	if err != nil {
		var zero T
		return zero, err
	}
	if *ran {
		return *val, nil
	}
	return decode[T](r, b)
}

// Remember returns the value at key decoded as T, or computes it with fn
// and stores it for ttl (NoExpiry: forever). Concurrent misses of a key
// share one computation (see Repository.Remember).
func Remember[T any](ctx context.Context, r *Repository, key string, ttl time.Duration, fn func(ctx context.Context) (T, error)) (T, error) {
	if b, ok, err := r.Get(ctx, key); err != nil || ok {
		if err != nil {
			var zero T
			return zero, err
		}
		return decode[T](r, b)
	}
	f, val, ran := typedCompute(r, fn)
	b, err := r.compute(ctx, key, func(ctx context.Context) ([]byte, error) {
		v, err := f(ctx)
		if err != nil {
			return nil, err
		}
		return v, r.Put(ctx, key, v, ttl)
	})
	return typedResult(r, b, err, val, ran)
}

// RememberForever is Remember with NoExpiry.
func RememberForever[T any](ctx context.Context, r *Repository, key string, fn func(ctx context.Context) (T, error)) (T, error) {
	return Remember(ctx, r, key, NoExpiry, fn)
}

// Sear is RememberForever.
func Sear[T any](ctx context.Context, r *Repository, key string, fn func(ctx context.Context) (T, error)) (T, error) {
	return Remember(ctx, r, key, NoExpiry, fn)
}

// Flexible is Repository.Flexible for a value of type T: fresh for fresh,
// served stale up to stale while it is refreshed after the request.
//
// The value is always decoded from the bytes Flexible returns: its
// refresh may run fn again later, on another goroutine.
func Flexible[T any](ctx context.Context, r *Repository, key string, fresh, stale time.Duration, fn func(ctx context.Context) (T, error), opts ...FlexibleOptions) (T, error) {
	b, err := r.Flexible(ctx, key, fresh, stale, func(ctx context.Context) ([]byte, error) {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		return r.codec.Marshal(v)
	}, opts...)
	if err != nil {
		var zero T
		return zero, err
	}
	return decode[T](r, b)
}
