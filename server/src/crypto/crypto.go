// Package crypto encrypts secrets that are stored in the database (AES-256-GCM).
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

const keySize = 32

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
	trimmed := strings.TrimSpace(base64Key)
	if trimmed == "" {
		return nil, ErrNoKey
	}
	key, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil || len(key) != keySize {
		return nil, ErrInvalidKey
	}
	return &Cipher{key: key}, nil
}

func (c *Cipher) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt seals the plaintext with a fresh random nonce.
func (c *Cipher) Encrypt(plaintext, associatedData []byte) ([]byte, error) {
	aead, err := c.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plaintext)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plaintext, associatedData), nil
}

// Decrypt opens a ciphertext created by Encrypt with the same key and associated data. Any mismatch returns ErrDecrypt.
func (c *Cipher) Decrypt(ciphertext, associatedData []byte) ([]byte, error) {
	aead, err := c.aead()
	if err != nil {
		return nil, ErrDecrypt
	}
	if len(ciphertext) < aead.NonceSize()+aead.Overhead() {
		return nil, ErrDecrypt
	}
	nonce, sealed := ciphertext[:aead.NonceSize()], ciphertext[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, sealed, associatedData)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plaintext, nil
}
