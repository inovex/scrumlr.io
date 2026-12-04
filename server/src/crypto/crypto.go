// Package crypto encrypts secrets that are stored in the database (AES-256-GCM).
package crypto

import "errors"

// EncryptionKeyEnv is the environment variable holding the base64 encoded 32 byte key.
const EncryptionKeyEnv = "SCRUMLR_SETTINGS_ENCRYPTION_KEY"

var (
	// ErrNoKey is returned when no encryption key is configured.
	ErrNoKey = errors.New("no encryption key configured")
	// ErrInvalidKey is returned when the configured key is not base64 or not 32 bytes long.
	ErrInvalidKey = errors.New("the encryption key must be 32 bytes, base64 encoded")
	// ErrDecrypt is returned when a ciphertext cannot be decrypted: wrong key, wrong associated data or manipulated data.
	ErrDecrypt = errors.New("unable to decrypt secret")
)

// Cipher encrypts and decrypts secrets with AES-256-GCM.
// A ciphertext is nonce || sealed data; the associated data binds a ciphertext to its owner (e.g. a database row id).
type Cipher struct {
	key []byte
}

// NewCipher creates a cipher from a base64 encoded 32 byte key.
// An empty key returns ErrNoKey, a malformed key ErrInvalidKey.
func NewCipher(base64Key string) (*Cipher, error) {
	panic("not implemented")
}

// Encrypt seals the plaintext with a fresh random nonce.
func (c *Cipher) Encrypt(plaintext, associatedData []byte) ([]byte, error) {
	panic("not implemented")
}

// Decrypt opens a ciphertext created by Encrypt with the same key and associated data. Any mismatch returns ErrDecrypt.
func (c *Cipher) Decrypt(ciphertext, associatedData []byte) ([]byte, error) {
	panic("not implemented")
}
