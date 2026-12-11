package hash

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// PHP's libargon2 settings: version 0x13 (19), 16-byte salts and 32-byte
// hashes.
const (
	argonVersion = argon2.Version
	argonSaltLen = 16
	argonKeyLen  = 32
)

// ArgonHasher hashes values with Argon2i or Argon2id, writing the PHC
// strings PHP's password_hash writes. It is the source framework's
// ArgonHasher and Argon2IdHasher.
type ArgonHasher struct {
	// Algorithm is Argon2i or Argon2id; empty means Argon2i.
	Algorithm string
	// Memory is the memory cost in KiB: 1024 when zero.
	Memory int
	// Time is the number of passes: 2 when zero.
	Time int
	// Threads is the parallelism: 2 when zero.
	Threads int
	// VerifyAlgorithm makes Check refuse hashes made with another
	// algorithm.
	VerifyAlgorithm bool
}

var _ Hasher = (*ArgonHasher)(nil)

// NewArgon2i returns an Argon2i hasher with the source framework's class
// defaults: 1024 KiB, 2 passes, 2 threads. The configuration defaults
// (config/hashing.php) are 65536 KiB, 4 passes and 1 thread.
func NewArgon2i() *ArgonHasher { return &ArgonHasher{Algorithm: Argon2i} }

// NewArgon2id is NewArgon2i for Argon2id.
func NewArgon2id() *ArgonHasher { return &ArgonHasher{Algorithm: Argon2id} }

func (h *ArgonHasher) algorithm() string {
	if h.Algorithm == Argon2id {
		return Argon2id
	}
	return Argon2i
}

func (h *ArgonHasher) params(opts Options) argonParams {
	pick := func(o, c, d int) int {
		switch {
		case o != 0:
			return o
		case c != 0:
			return c
		}
		return d
	}
	return argonParams{
		memory:  uint32(clampU32(pick(opts.Memory, h.Memory, 1024))),
		time:    uint32(clampU32(pick(opts.Time, h.Time, 2))),
		threads: uint8(clampU8(pick(opts.Threads, h.Threads, 2))),
	}
}

// Info describes hashed: see GetInfo.
func (h *ArgonHasher) Info(hashed string) Info { return GetInfo(hashed) }

// Make hashes plain with the configured options.
func (h *ArgonHasher) Make(plain string) (string, error) { return h.MakeWith(plain, Options{}) }

// MakeWith hashes plain, using opts.Memory, opts.Time and opts.Threads
// when they are set.
func (h *ArgonHasher) MakeWith(plain string, opts Options) (string, error) {
	// Negative options clamp to zero and fail here.
	p := h.params(opts)
	if p.time < 1 || p.threads < 1 || p.memory < 8*uint32(p.threads) {
		return "", fmt.Errorf("%w: Argon2 memory %d, time %d, threads %d", ErrNotSupported, p.memory, p.time, p.threads)
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotSupported, err)
	}
	p.algo = h.algorithm()
	p.version = argonVersion
	p.salt = salt
	p.key = argonKey(p, []byte(plain), argonKeyLen)
	return p.String(), nil
}

// Check reports whether plain matches hashed.
func (h *ArgonHasher) Check(plain, hashed string) bool {
	ok, _ := h.Verify(plain, hashed)
	return ok
}

// Verify is Check returning ErrWrongAlgorithm when VerifyAlgorithm is set
// and hashed was made with another algorithm.
func (h *ArgonHasher) Verify(plain, hashed string) (bool, error) {
	if hashed == "" {
		return false, nil
	}
	if h.VerifyAlgorithm && GetInfo(hashed).AlgoName != h.algorithm() {
		name := "Argon2i"
		if h.algorithm() == Argon2id {
			name = "Argon2id"
		}
		return false, fmt.Errorf("%w: this password does not use the %s algorithm", ErrWrongAlgorithm, name)
	}
	return check(plain, hashed), nil
}

// NeedsRehash reports whether hashed is not a hash of this algorithm with
// the configured options.
func (h *ArgonHasher) NeedsRehash(hashed string) bool { return h.NeedsRehashWith(hashed, Options{}) }

// NeedsRehashWith is NeedsRehash with overridden options.
func (h *ArgonHasher) NeedsRehashWith(hashed string, opts Options) bool {
	info := GetInfo(hashed)
	if info.AlgoName != h.algorithm() {
		return true
	}
	p := h.params(opts)
	return info.Options["memory_cost"] != int(p.memory) ||
		info.Options["time_cost"] != int(p.time) ||
		info.Options["threads"] != int(p.threads)
}

// VerifyConfiguration reports whether hashed uses this algorithm with no
// option above the configured one.
func (h *ArgonHasher) VerifyConfiguration(hashed string) bool {
	info := GetInfo(hashed)
	if info.AlgoName != h.algorithm() {
		return false
	}
	if _, err := parseArgon(hashed); err != nil {
		return false
	}
	p := h.params(Options{})
	return info.Options["memory_cost"] <= int(p.memory) &&
		info.Options["time_cost"] <= int(p.time) &&
		info.Options["threads"] <= int(p.threads)
}

// argonParams is a parsed PHC string:
// $argon2id$v=19$m=65536,t=4,p=1$<salt>$<hash>.
type argonParams struct {
	algo    string
	version int
	memory  uint32
	time    uint32
	threads uint8
	salt    []byte
	key     []byte
}

func (p argonParams) String() string {
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$%s$v=%d$m=%d,t=%d,p=%d$%s$%s",
		p.algo, p.version, p.memory, p.time, p.threads, enc.EncodeToString(p.salt), enc.EncodeToString(p.key))
}

var errBadArgon = errors.New("hash: malformed Argon2 hash")

func parseArgon(hashed string) (argonParams, error) {
	var p argonParams
	parts := strings.Split(hashed, "$")
	// "", algo, v=19, m=..,t=..,p=.., salt, hash
	if len(parts) != 6 || parts[0] != "" {
		return p, errBadArgon
	}
	p.algo = parts[1]
	if p.algo != Argon2i && p.algo != Argon2id {
		return p, errBadArgon
	}
	v, ok := strings.CutPrefix(parts[2], "v=")
	if !ok {
		return p, errBadArgon
	}
	ver, err := strconv.Atoi(v)
	if err != nil {
		return p, errBadArgon
	}
	p.version = ver
	for kv := range strings.SplitSeq(parts[3], ",") {
		k, val, ok := strings.Cut(kv, "=")
		if !ok {
			return p, errBadArgon
		}
		n, err := strconv.ParseUint(val, 10, 32)
		if err != nil {
			return p, errBadArgon
		}
		switch k {
		case "m":
			p.memory = uint32(n)
		case "t":
			p.time = uint32(n)
		case "p":
			if n > 255 {
				return p, errBadArgon
			}
			p.threads = uint8(n)
		default:
			return p, errBadArgon
		}
	}
	if p.time < 1 || p.threads < 1 || p.memory < 8*uint32(p.threads) {
		return p, errBadArgon
	}
	if p.salt, err = decodeB64(parts[4]); err != nil || len(p.salt) < 8 {
		return p, errBadArgon
	}
	if p.key, err = decodeB64(parts[5]); err != nil || len(p.key) < 4 {
		return p, errBadArgon
	}
	return p, nil
}

// decodeB64 reads the unpadded base64 PHC strings use; it also accepts
// padding.
func decodeB64(s string) ([]byte, error) {
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

func argonKey(p argonParams, plain []byte, n int) []byte {
	if p.algo == Argon2id {
		return argon2.IDKey(plain, p.salt, p.time, p.memory, p.threads, uint32(n))
	}
	return argon2.Key(plain, p.salt, p.time, p.memory, p.threads, uint32(n))
}

func checkArgon(plain, hashed string) bool {
	p, err := parseArgon(hashed)
	// x/crypto implements version 0x13 only; PHP has written it since
	// PHP 7.2, the first release with Argon2.
	if err != nil || p.version != argonVersion {
		return false
	}
	got := argonKey(p, []byte(plain), len(p.key))
	return subtle.ConstantTimeCompare(got, p.key) == 1
}

func clampU32(n int) int {
	if n < 0 {
		return 0
	}
	if n > 1<<32-1 {
		return 1<<32 - 1
	}
	return n
}

func clampU8(n int) int {
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return n
}
