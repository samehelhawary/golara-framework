package strata

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// Encrypted is the encrypted cast: the column holds a payload made by the
// application encrypter (see SetEncrypter), readable by the source
// framework with the same APP_KEY. It covers encrypted, encrypted:array,
// encrypted:collection, encrypted:object, AsEncryptedCollection and
// AsEncryptedArrayObject:
//
//	Secret  strata.Encrypted[string]                         // encrypted
//	Token   strata.Encrypted[*string]                        // encrypted, nullable
//	Options strata.Encrypted[map[string]any]                 // encrypted:array
//	Items   strata.Encrypted[collection.Collection[Item]]    // AsEncryptedCollection
//
// As in the source, a string is encrypted as is (the payload of
// Crypt::encryptString), and any other value is JSON-encoded first, so
// encrypted:array and AsEncryptedCollection payloads are interchangeable
// with the source's.
//
// NULL: a NULL column scans into the zero V. Encrypted[*string] writes a
// nil pointer as NULL; other types follow JSON: a V whose JSON is null (a
// nil map, slice or pointer) is NULL. A string V is never NULL.
//
// Serialization: the column is encrypted in the database only. MarshalJSON
// writes the decrypted V, so a model's JSON and ToMap show the plaintext,
// as the source framework's encrypted casts do. Tag the field hidden:""
// (or use MakeHidden) to keep it out of the output.
//
// Dirty tracking compares plaintexts, so loading and saving a model does
// not rewrite its encrypted columns. When the encrypter has previous keys
// the columns always count as changed, so saving re-encrypts them with the
// current key, as the source framework does.
type Encrypted[T any] struct {
	V T
	// plain is the plaintext as last read from or recorded for the database.
	plain []byte
}

// NewEncrypted returns an Encrypted cast holding v.
func NewEncrypted[T any](v T) Encrypted[T] { return Encrypted[T]{V: v} }

// Get returns the value.
func (e Encrypted[T]) Get() T { return e.V }

// plaintext returns the plaintext of V; nil for NULL.
func (e *Encrypted[T]) plaintext() ([]byte, error) {
	switch v := any(&e.V).(type) {
	case *string:
		return []byte(*v), nil
	case **string:
		if *v == nil {
			return nil, nil
		}
		return []byte(**v), nil
	}
	b, err := marshalJSON(&e.V)
	if err != nil {
		return nil, fmt.Errorf("strata: encrypted cast: %w", err)
	}
	if string(b) == "null" {
		return nil, nil
	}
	return b, nil
}

// setPlaintext decodes a plaintext into V.
func (e *Encrypted[T]) setPlaintext(p []byte) error {
	switch v := any(&e.V).(type) {
	case *string:
		*v = string(p)
		return nil
	case **string:
		s := string(p)
		*v = &s
		return nil
	}
	if err := json.Unmarshal(p, &e.V); err != nil {
		return fmt.Errorf("strata: encrypted cast: %w", err)
	}
	return nil
}

// Scan decrypts a database payload. Values assigned by Fill that are not
// strings or bytes (a map for Encrypted[map[string]any]) are converted to
// V through JSON; strings and bytes are always payloads.
func (e *Encrypted[T]) Scan(src any) error {
	var zero T
	e.V = zero
	e.plain = nil
	payload, ok := textOf(src)
	if !ok {
		switch x := src.(type) {
		case nil:
			return nil
		case T:
			e.V = x
			return nil
		case Encrypted[T]:
			e.V = x.V
			return nil
		}
		b, err := marshalJSON(src)
		if err == nil {
			err = json.Unmarshal(b, &e.V)
		}
		if err != nil {
			return fmt.Errorf("strata: encrypted cast: cannot convert %T: %w", src, err)
		}
		return nil
	}
	enc := CurrentEncrypter()
	if enc == nil {
		return ErrNoEncrypter
	}
	p, err := enc.Decrypt(payload)
	if err != nil {
		return err
	}
	if err := e.setPlaintext(p); err != nil {
		return err
	}
	e.plain = p
	return nil
}

// Value encrypts V, or returns nil for NULL.
func (e Encrypted[T]) Value() (driver.Value, error) {
	p, err := e.plaintext()
	if p == nil || err != nil {
		return nil, err
	}
	enc := CurrentEncrypter()
	if enc == nil {
		return nil, ErrNoEncrypter
	}
	return enc.Encrypt(p)
}

// MarshalJSON encodes the decrypted V: serialized output holds the
// plaintext, not the payload stored in the column.
func (e Encrypted[T]) MarshalJSON() ([]byte, error) { return marshalJSON(&e.V) }

// UnmarshalJSON decodes into V.
func (e *Encrypted[T]) UnmarshalJSON(b []byte) error {
	e.plain = nil
	return json.Unmarshal(b, &e.V)
}

// StrataEquivalent implements CastComparer by comparing plaintexts.
func (e Encrypted[T]) StrataEquivalent(original any) bool {
	o, ok := original.(Encrypted[T])
	if !ok {
		return false
	}
	if enc := CurrentEncrypter(); enc != nil && len(enc.AllKeys()) > 1 {
		return false
	}
	cur, err := e.plaintext()
	if err != nil {
		return false
	}
	prev := o.plain
	if prev == nil {
		if prev, err = o.plaintext(); err != nil {
			return false
		}
	}
	if (cur == nil) != (prev == nil) {
		return false
	}
	switch any(e.V).(type) {
	case string, *string:
		return bytes.Equal(cur, prev)
	}
	return jsonEquivalent(cur, prev)
}

// StrataSnapshot implements CastSnapshotter: it records the plaintext.
func (e *Encrypted[T]) StrataSnapshot() {
	e.plain, _ = e.plaintext()
}
