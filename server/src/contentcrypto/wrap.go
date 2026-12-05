package contentcrypto

import (
	"context"
	"uuid"
)

// WrappedKey is a data key encrypted with the key encryption key of the given version.
type WrappedKey struct {
	KEKVersion uint32
	Ciphertext []byte
}

// KeyWrapper encrypts and decrypts per-board data keys.
type KeyWrapper interface {
	Wrap(ctx context.Context, boardID uuid.UUID, dek []byte) (WrappedKey, error)
	Unwrap(ctx context.Context, boardID uuid.UUID, wk WrappedKey) ([]byte, error)
	ActiveVersion() uint32
	Versions() []uint32
}

// NewLocalKeyWrapper wraps data keys with AES-256-GCM using the keys of the keyring.
func NewLocalKeyWrapper(k *Keyring) KeyWrapper {
	panic("not implemented")
}

// NewDataKey returns 32 random bytes for a new board data key.
func NewDataKey() ([]byte, error) {
	panic("not implemented")
}
