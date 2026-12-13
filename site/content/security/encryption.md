# Encryption

Golara encrypts with AES-256-CBC and an HMAC-SHA-256 signature, or with AES-GCM, using the `crypt` package. Payloads use the source framework's format: a value encrypted by a PHP application with the same key decrypts in Golara, and the other way round.

## Configuration

The key is `APP_KEY` in `.env`. A new application has one; `key:generate` writes a new one:

```sh
go run ./cmd/app key:generate
```

The key is 32 random bytes, written as `base64:...`. `APP_CIPHER` (the `app.cipher` setting) picks the cipher: `AES-256-CBC` (the default), `AES-128-CBC`, `AES-256-GCM` or `AES-128-GCM`.

### Rotating keys

When you change `APP_KEY`, list the old keys in `APP_PREVIOUS_KEYS`, separated by commas. New values are encrypted with the current key; values encrypted with a previous key still decrypt, so users keep their sessions:

```sh
APP_KEY="base64:J63qRTDLub5NuZvP+kb8YIorGS6qFYHKVo6u7179stY="
APP_PREVIOUS_KEYS="base64:2nLsGFGzyoae2ax3EF2Lyq/hH6QghBGLIq5uL+Gp8/w="
```

## Encrypting and decrypting

`app.Encrypter()` returns the application's encrypter. It fails with `foundation.ErrMissingAppKey` when there is no key.

```go
func storeToken(ctx context.Context, app *foundation.App, token string) (string, error) {
	enc, err := app.Encrypter()
	if err != nil {
		return "", err
	}
	payload, err := enc.EncryptString(token)
	if err != nil {
		return "", err
	}

	plain, err := enc.DecryptString(payload)
	if err != nil {
		// The payload was changed or encrypted with another key.
		return "", err
	}
	_ = plain
	return payload, nil
}
```

`EncryptString` and `DecryptString` work on strings, `Encrypt` and `Decrypt` on bytes. A payload that was tampered with, or that no current or previous key can open, fails with an error wrapping `crypt.ErrDecrypt`.

The source framework's `encrypt()` serializes the value with PHP's `serialize` first. `EncryptPHPString` and `DecryptPHPString` read and write that form, for values shared with a PHP application.

### An encrypter of your own

`crypt.New` builds an encrypter from any key, for example to encrypt with a key that is not the application's:

```go
func ownEncrypter() (*crypt.Encrypter, error) {
	key := crypt.GenerateKey(crypt.AES256CBC) // 32 random bytes
	return crypt.New(key, crypt.AES256CBC)
}
```

`crypt.ParseKey` reads a `base64:` key from configuration.

## Encrypted model attributes

A Strata model field of type `strata.Encrypted[T]` is stored encrypted and decrypted when read, the source framework's `encrypted` cast. See [Mutators and casts](../strata/casts.md).

## Cookies

Cookies the application sets are encrypted by the `EncryptCookies` middleware of the `web` group, with the same key. See [Responses](../basics/responses.md).

API reference: [`crypt`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/crypt).
