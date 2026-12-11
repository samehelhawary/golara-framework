package hash

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// bcryptMaxBytes is the number of bytes bcrypt uses: PHP ignores the rest
// of a longer value, and so does Golara, so that hashes match.
const bcryptMaxBytes = 72

// BcryptHasher hashes values with bcrypt, writing PHP's $2y$ hashes. It is
// the source framework's BcryptHasher.
type BcryptHasher struct {
	// Rounds is the cost: 12 when zero.
	Rounds int
	// VerifyAlgorithm makes Check refuse hashes that are not bcrypt.
	VerifyAlgorithm bool
	// Limit, when positive, is the longest value in bytes Make accepts.
	Limit int
}

var _ Hasher = (*BcryptHasher)(nil)

// NewBcrypt returns a bcrypt hasher with the source framework's defaults:
// 12 rounds, no algorithm check and no limit.
func NewBcrypt() *BcryptHasher { return &BcryptHasher{Rounds: 12} }

func (h *BcryptHasher) rounds(opts Options) int {
	if opts.Rounds != 0 {
		return opts.Rounds
	}
	if h.Rounds != 0 {
		return h.Rounds
	}
	return 12
}

// Info describes hashed: see GetInfo.
func (h *BcryptHasher) Info(hashed string) Info { return GetInfo(hashed) }

// Make hashes plain with the configured rounds.
func (h *BcryptHasher) Make(plain string) (string, error) { return h.MakeWith(plain, Options{}) }

// MakeWith hashes plain, using opts.Rounds when it is set.
func (h *BcryptHasher) MakeWith(plain string, opts Options) (string, error) {
	if h.Limit > 0 && len(plain) > h.Limit {
		return "", fmt.Errorf("%w: value must be less than %d bytes", ErrValueTooLong, h.Limit)
	}
	cost := h.rounds(opts)
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		return "", fmt.Errorf("%w: bcrypt cost %d", ErrNotSupported, cost)
	}
	b, err := bcrypt.GenerateFromPassword(truncate72(plain), cost)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotSupported, err)
	}
	// x/crypto writes $2a$; the algorithm is the same, and PHP writes $2y$.
	b[2] = 'y'
	return string(b), nil
}

// Check reports whether plain matches hashed.
func (h *BcryptHasher) Check(plain, hashed string) bool {
	ok, _ := h.Verify(plain, hashed)
	return ok
}

// Verify is Check returning ErrWrongAlgorithm when VerifyAlgorithm is set
// and hashed is not a bcrypt hash.
func (h *BcryptHasher) Verify(plain, hashed string) (bool, error) {
	if hashed == "" {
		return false, nil
	}
	if h.VerifyAlgorithm && GetInfo(hashed).AlgoName != Bcrypt {
		return false, fmt.Errorf("%w: this password does not use the Bcrypt algorithm", ErrWrongAlgorithm)
	}
	return check(plain, hashed), nil
}

// NeedsRehash reports whether hashed is not a bcrypt hash with the
// configured rounds.
func (h *BcryptHasher) NeedsRehash(hashed string) bool { return h.NeedsRehashWith(hashed, Options{}) }

// NeedsRehashWith is NeedsRehash with opts.Rounds, when set.
func (h *BcryptHasher) NeedsRehashWith(hashed string, opts Options) bool {
	info := GetInfo(hashed)
	return info.AlgoName != Bcrypt || info.Options["cost"] != h.rounds(opts)
}

// VerifyConfiguration reports whether hashed is a bcrypt hash whose cost
// is not above the configured rounds.
func (h *BcryptHasher) VerifyConfiguration(hashed string) bool {
	info := GetInfo(hashed)
	if info.AlgoName != Bcrypt {
		return false
	}
	cost, ok := info.Options["cost"]
	return ok && cost <= h.rounds(Options{})
}

func isBcrypt(hashed string) bool {
	return len(hashed) == 60 && hashed[0] == '$' && hashed[1] == '2' &&
		(hashed[2] == 'a' || hashed[2] == 'b' || hashed[2] == 'y') && hashed[3] == '$'
}

func checkBcrypt(plain, hashed string) bool {
	// x/crypto reads the minor version but computes the same hash for
	// $2a$, $2b$ and $2y$.
	return bcrypt.CompareHashAndPassword([]byte(hashed), truncate72(plain)) == nil
}

func truncate72(s string) []byte {
	b := []byte(s)
	if len(b) > bcryptMaxBytes {
		b = b[:bcryptMaxBytes]
	}
	return b
}
