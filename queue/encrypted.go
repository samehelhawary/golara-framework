package queue

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// ShouldBeEncrypted marks a job whose payload command is encrypted with
// the application key, so that the queue backend never stores its fields
// in clear text.
type ShouldBeEncrypted interface {
	ShouldBeEncrypted()
}

// ErrNoEncrypter is returned for an encrypted job when the manager has no
// encrypter (WithEncrypter).
var ErrNoEncrypter = errors.New("queue: no encrypter configured for encrypted jobs")

// encryptCommand replaces the JSON command of an encrypted job with a
// JSON string holding the encrypted command. Like the source framework,
// the plain text is wrapped in PHP's serialize() string format, so that
// the source framework's decrypt() reads it.
func (m *Manager) encryptCommand(job Handler, cmd []byte) ([]byte, error) {
	if _, ok := job.(ShouldBeEncrypted); !ok {
		return cmd, nil
	}
	if m.sig.encF == nil {
		return nil, ErrNoEncrypter
	}
	enc, err := m.sig.encF()
	if err != nil {
		return nil, err
	}
	s, err := enc.EncryptPHPString(string(cmd))
	if err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

// commandPlain returns a payload's command in clear: a JSON command as
// it is, and the serialized PHP command or the decrypted command of an
// encrypted one. php reports whether the result is PHP-serialized.
func (m *Manager) commandPlain(p *Payload) (cmd []byte, php bool, err error) {
	if !p.IsPHP() {
		return p.Data.Command, false, nil
	}
	var s string
	if err := json.Unmarshal(p.Data.Command, &s); err != nil {
		return nil, false, fmt.Errorf("queue: invalid PHP command: %w", err)
	}
	if !isEncrypted(s) {
		return []byte(s), true, nil
	}
	if m == nil || m.sig.encF == nil {
		return nil, false, fmt.Errorf("%w: unable to extract job payload", ErrNoEncrypter)
	}
	enc, err := m.sig.encF()
	if err != nil {
		return nil, false, err
	}
	plain, err := enc.DecryptPHPString(s)
	if err != nil {
		return nil, false, fmt.Errorf("queue: decrypting the job payload: %w", err)
	}
	return []byte(plain), !json.Valid([]byte(plain)), nil
}

// isEncrypted tells an encrypted command (the base64 of the encrypter's
// JSON envelope) from a PHP-serialized one ("O:8:...", "i:1;"), which the
// source framework tells apart by its "O:" prefix.
func isEncrypted(s string) bool {
	if len(s) >= 2 && (s[1] == ':' || s[1] == ';') {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(b) > 0 && b[0] == '{'
}
