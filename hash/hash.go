package hash

import (
	"errors"
	"strconv"
	"strings"
)

var (
	// ErrNotSupported is returned when a value cannot be hashed with the
	// given options, such as a bcrypt cost below 4 or an Argon2 time of
	// zero. The source framework throws "Bcrypt hashing not supported." or
	// "Argon2 hashing not supported." in that case.
	ErrNotSupported = errors.New("hash: hashing not supported")
	// ErrValueTooLong is returned by the bcrypt hasher when a limit is set
	// and the value is longer.
	ErrValueTooLong = errors.New("hash: value is too long to hash")
	// ErrWrongAlgorithm is returned by Verify when the hasher verifies the
	// algorithm and the hash was made with another one.
	ErrWrongAlgorithm = errors.New("hash: the hashed value does not use the expected algorithm")
)

// Algorithm names, as PHP's password_get_info reports them in algoName.
const (
	Bcrypt   = "bcrypt"
	Argon2i  = "argon2i"
	Argon2id = "argon2id"
	Unknown  = "unknown"
)

// Options override a hasher's configured options for one call. A zero
// field keeps the configured value. Rounds applies to bcrypt; Memory (in
// KiB), Time and Threads apply to Argon2.
type Options struct {
	Rounds  int
	Memory  int
	Time    int
	Threads int
}

// Hasher hashes and checks values. It is the source framework's
// Illuminate\Contracts\Hashing\Hasher; it satisfies auth.Hasher.
type Hasher interface {
	// Info describes a hashed value: see GetInfo.
	Info(hashed string) Info
	// Make hashes a value with the configured options.
	Make(plain string) (string, error)
	// MakeWith hashes a value, overriding the configured options.
	MakeWith(plain string, opts Options) (string, error)
	// Check reports whether plain matches hashed. An empty hash never
	// matches. When the hasher verifies the algorithm, a hash made with
	// another algorithm does not match either: use Verify to tell the
	// two apart.
	Check(plain, hashed string) bool
	// Verify is Check that returns ErrWrongAlgorithm, as the source
	// framework throws, when the hasher verifies the algorithm and hashed
	// was made with another one.
	Verify(plain, hashed string) (bool, error)
	// NeedsRehash reports whether hashed was made with other options or
	// another algorithm than the configured ones.
	NeedsRehash(hashed string) bool
	// NeedsRehashWith is NeedsRehash with overridden options.
	NeedsRehashWith(hashed string, opts Options) bool
	// VerifyConfiguration reports whether hashed uses this hasher's
	// algorithm with options no stronger than the configured ones.
	VerifyConfiguration(hashed string) bool
}

// Info describes a hashed value, as PHP's password_get_info does.
type Info struct {
	// Algo is PHP's algorithm identifier: "2y", "argon2i", "argon2id", or
	// "" when the value is not a recognised hash (null in PHP).
	Algo string
	// AlgoName is "bcrypt", "argon2i", "argon2id" or "unknown".
	AlgoName string
	// Options holds "cost" for bcrypt, and "memory_cost", "time_cost" and
	// "threads" for Argon2. It is empty for unknown values.
	Options map[string]int
}

// GetInfo describes hashed as PHP's password_get_info does. Like PHP, it
// only recognises bcrypt hashes with the $2y$ prefix: $2a$ and $2b$ hashes
// still verify, but report an unknown algorithm.
func GetInfo(hashed string) Info {
	switch {
	case len(hashed) == 60 && strings.HasPrefix(hashed, "$2y$"):
		cost, err := strconv.Atoi(hashed[4:6])
		if err != nil {
			cost = 0
		}
		return Info{Algo: "2y", AlgoName: Bcrypt, Options: map[string]int{"cost": cost}}
	case strings.HasPrefix(hashed, "$argon2id$"):
		return argonInfo(Argon2id, hashed)
	case strings.HasPrefix(hashed, "$argon2i$"):
		return argonInfo(Argon2i, hashed)
	}
	return Info{AlgoName: Unknown, Options: map[string]int{}}
}

func argonInfo(algo, hashed string) Info {
	opts := map[string]int{}
	if p, err := parseArgon(hashed); err == nil {
		opts["memory_cost"] = int(p.memory)
		opts["time_cost"] = int(p.time)
		opts["threads"] = int(p.threads)
	} else {
		// PHP reports PASSWORD_ARGON2_DEFAULT_* when the parameters
		// cannot be read.
		opts["memory_cost"] = 65536
		opts["time_cost"] = 4
		opts["threads"] = 1
	}
	return Info{Algo: algo, AlgoName: algo, Options: opts}
}

// IsHashed reports whether value is a recognised hash: the source
// framework's Hash::isHashed.
func IsHashed(value string) bool { return GetInfo(value).Algo != "" }

// check is the source framework's AbstractHasher::check, with
// PHP's password_verify for the algorithms Golara supports.
func check(plain, hashed string) bool {
	if hashed == "" {
		return false
	}
	switch {
	case isBcrypt(hashed):
		return checkBcrypt(plain, hashed)
	case strings.HasPrefix(hashed, "$argon2"):
		return checkArgon(plain, hashed)
	}
	return false
}
