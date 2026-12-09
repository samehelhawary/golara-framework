package crypt

import (
	"crypto/sha1" //nolint:gosec // HMAC-SHA1 is the source framework's cookie prefix format
	"hash"
)

func sha1New() hash.Hash { return sha1.New() }
