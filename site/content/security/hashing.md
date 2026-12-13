# Hashing

The `hash` package hashes passwords with bcrypt or Argon2. Hashes use PHP's format (`$2y$...`, `$argon2id$...`), so the users table of a PHP application works unchanged: its users can log in to the Golara port with their existing passwords.

## Configuration

The `hashing` settings come from `.env`:

| Variable | Default | Meaning |
|---|---|---|
| `HASH_DRIVER` | `bcrypt` | `bcrypt`, `argon` (Argon2i) or `argon2id` |
| `BCRYPT_ROUNDS` | `12` | bcrypt cost |
| `ARGON_MEMORY`, `ARGON_TIME`, `ARGON_THREADS` | `65536`, `4`, `1` | Argon2 cost |
| `HASH_VERIFY` | `true` | reject hashes made with another algorithm |

Tests usually lower `BCRYPT_ROUNDS` (the starter app's `.env.testing` sets `4`) so that hashing does not slow them down.

## Hashing and checking passwords

For the "forgot password" flow, see [Resetting passwords](passwords.md).

`app.Hash()` returns the hash manager, which uses the default driver:

```go
func register(app *foundation.App, password string) (string, error) {
	hashed, err := app.Hash().Make(password)
	if err != nil {
		return "", err
	}
	return hashed, nil
}

func checkPassword(app *foundation.App, plain, hashed string) bool {
	return app.Hash().Check(plain, hashed)
}
```

`Check` reports false for an empty hash. When `HASH_VERIFY` is on, a hash made with another algorithm does not match either; `Verify` tells the two cases apart by returning `hash.ErrWrongAlgorithm`.

### Cost for one hash

`MakeWith` overrides the configured cost for one call:

```go
func strongHash(app *foundation.App, password string) (string, error) {
	return app.Hash().MakeWith(password, hash.Options{Rounds: 14})
}
```

`Options.Rounds` applies to bcrypt; `Memory` (in KiB), `Time` and `Threads` to Argon2. A zero field keeps the configured value.

### Rehashing

When you raise the cost or change the driver, `NeedsRehash` reports which stored hashes are weaker than the configuration:

```go
func rehashIfNeeded(app *foundation.App, plain, stored string) (string, bool, error) {
	if !app.Hash().Check(plain, stored) || !app.Hash().NeedsRehash(stored) {
		return stored, false, nil
	}
	fresh, err := app.Hash().Make(plain)
	return fresh, err == nil, err
}
```

The authentication guards do this themselves after a successful login (`hashing.rehash_on_login`, on by default), as the source framework does.

## Other drivers and inspection

`app.Hash().Driver("argon2id")` returns a specific hasher. `hash.GetInfo(hashed)` describes a hash (its algorithm and options, as PHP's `password_get_info`), and `hash.IsHashed(value)` reports whether a value is a recognised hash.

```go
func describe(hashed string) string {
	info := hash.GetInfo(hashed)
	return info.AlgoName // "bcrypt", "argon2i", "argon2id" or "unknown"
}
```

In a container factory, depend on `hash.Hasher`, which the application binds to its manager.

API reference: [`hash`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/hash).
