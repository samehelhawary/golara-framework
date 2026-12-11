// Package hash hashes passwords with bcrypt, Argon2i and Argon2id. It is
// the source framework's Illuminate\Hashing.
//
// Hashes are PHP's: bcrypt hashes use the $2y$ prefix and Argon2 hashes
// are PHC strings ($argon2id$v=19$m=65536,t=4,p=1$salt$hash), so a Golara
// application and a PHP one can share a users table. GetInfo is PHP's
// password_get_info. Values longer than 72 bytes are truncated for bcrypt,
// as PHP does.
//
// Manager reads config/hashing.php (Config) and hashes with its default
// driver; every hasher, and the Manager, satisfies auth.Hasher.
package hash
