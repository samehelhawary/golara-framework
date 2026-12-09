// Package crypt encrypts and decrypts values with an application key. It is
// the Golara form of the source framework's Encrypter, and its payloads are
// wire-compatible with it: a value encrypted here decrypts in a PHP app that
// shares the same APP_KEY and cipher, and the other way round.
//
// A payload is base64(JSON{"iv","value","mac","tag"}):
//
//   - iv is the base64 initialization vector (16 bytes for CBC, 12 for GCM);
//   - value is the base64 ciphertext (PKCS#7 padded for CBC);
//   - mac is the lowercase hex HMAC-SHA256 of iv.value (the two base64
//     strings concatenated), keyed with the encryption key; empty for GCM;
//   - tag is the base64 GCM authentication tag; empty for CBC.
//
// Supported ciphers are AES-128-CBC, AES-256-CBC (the default), AES-128-GCM
// and AES-256-GCM.
//
// The source framework's encrypt() wraps values with PHP's serialize() by
// default. Golara does not serialize PHP values: Encrypt and EncryptString
// encrypt raw bytes, like the source's encryptString(). For interop with a
// PHP app that used encrypt() on a string, use EncryptPHPString and
// DecryptPHPString, which add or remove the s:N:"..."; wrapper.
package crypt
