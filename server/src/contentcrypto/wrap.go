package contentcrypto

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"uuid"
)

// wrapLabel prefixes the associated data of a wrapped board key.
const wrapLabel = "scrumlr/board-key/v1"

// WrappedKey is a data key encrypted with the key encryption key of the given version.
// DEKVersion is the version of the wrapped data key; it is bound through the associated data.
// Ciphertext is nonce (12 bytes) || AES-256-GCM ciphertext and tag.
type WrappedKey struct {
	KEKVersion uint32
	DEKVersion uint32
	Ciphertext []byte
}

// KeyWrapper encrypts and decrypts per-board data keys.
//
// The buffer returned by Unwrap belongs to the caller, who must overwrite it with [Zero]
// once the key is no longer needed (for example when it is evicted from a cache).
type KeyWrapper interface {
	Wrap(ctx context.Context, boardID uuid.UUID, dekVersion uint32, dek []byte) (WrappedKey, error)
	Unwrap(ctx context.Context, boardID uuid.UUID, wk WrappedKey) ([]byte, error)
	ActiveVersion() uint32
	Versions() []uint32
}

type localKeyWrapper struct {
	keys *Keyring
}

// NewLocalKeyWrapper wraps data keys with AES-256-GCM using the keys of the keyring.
// New wraps use the active key; Unwrap uses the version stored in the wrapped key.
// A nil keyring is a programming error and panics immediately.
func NewLocalKeyWrapper(k *Keyring) KeyWrapper {
	if k == nil {
		panic("contentcrypto: NewLocalKeyWrapper requires a keyring, got nil")
	}
	return &localKeyWrapper{keys: k}
}

func (w *localKeyWrapper) ActiveVersion() uint32 { return w.keys.ActiveVersion() }

func (w *localKeyWrapper) Versions() []uint32 { return w.keys.Versions() }

func (w *localKeyWrapper) Wrap(ctx context.Context, boardID uuid.UUID, dekVersion uint32, dek []byte) (WrappedKey, error) {
	if err := ctx.Err(); err != nil {
		return WrappedKey{}, err
	}
	if len(dek) != keySize {
		return WrappedKey{}, fmt.Errorf("%w: must be %d bytes", ErrInvalidDataKey, keySize)
	}
	if boardID == uuid.Nil() {
		return WrappedKey{}, fmt.Errorf("%w: board", ErrNilID)
	}
	if dekVersion == 0 {
		return WrappedKey{}, fmt.Errorf("%w: data key version must be positive", ErrInvalidVersion)
	}

	var wk WrappedKey
	err := w.keys.withActiveKey(func(version uint32, kek []byte) error {
		gcm, err := newAEAD(kek)
		if err != nil {
			return err
		}
		nonce := make([]byte, gcm.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return fmt.Errorf("generate nonce: %w", err)
		}
		wk = WrappedKey{
			KEKVersion: version,
			DEKVersion: dekVersion,
			Ciphertext: gcm.Seal(nonce, nonce, dek, wrapAssociatedData(boardID, version, dekVersion)),
		}
		return nil
	})
	if err != nil {
		return WrappedKey{}, err
	}
	return wk, nil
}

func (w *localKeyWrapper) Unwrap(ctx context.Context, boardID uuid.UUID, wk WrappedKey) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if boardID == uuid.Nil() {
		return nil, fmt.Errorf("%w: board", ErrNilID)
	}

	var dek []byte
	err := w.keys.withKey(wk.KEKVersion, func(kek []byte) error {
		gcm, err := newAEAD(kek)
		if err != nil {
			return err
		}
		if len(wk.Ciphertext) < gcm.NonceSize()+gcm.Overhead() {
			return ErrDecrypt
		}
		nonce, sealed := wk.Ciphertext[:gcm.NonceSize()], wk.Ciphertext[gcm.NonceSize():]
		plain, err := gcm.Open(nil, nonce, sealed, wrapAssociatedData(boardID, wk.KEKVersion, wk.DEKVersion))
		if err != nil {
			return ErrDecrypt
		}
		if len(plain) != keySize {
			Zero(plain)
			return ErrDecrypt
		}
		dek = plain
		return nil
	})
	if err != nil {
		return nil, err
	}
	return dek, nil
}

// wrapAssociatedData is "scrumlr/board-key/v1" || boardID (16 bytes) || KEK version || DEK version
// (each uint32 big-endian).
func wrapAssociatedData(boardID uuid.UUID, kekVersion, dekVersion uint32) []byte {
	ad := make([]byte, 0, len(wrapLabel)+len(boardID)+8)
	ad = append(ad, wrapLabel...)
	ad = append(ad, boardID[:]...)
	ad = binary.BigEndian.AppendUint32(ad, kekVersion)
	return binary.BigEndian.AppendUint32(ad, dekVersion)
}

// newAEAD creates AES-256-GCM for a single operation. The cipher is not cached, so that
// no long-lived key schedule outlives Close; the short-lived copy is left to the garbage collector.
func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	return gcm, nil
}

// NewDataKey returns 32 random bytes from crypto/rand for a new board data key. It is never derived.
// The buffer belongs to the caller, who must overwrite it with [Zero] once it is no longer needed.
func NewDataKey() ([]byte, error) {
	dek := make([]byte, keySize)
	if _, err := rand.Read(dek); err != nil {
		return nil, fmt.Errorf("generate data key: %w", err)
	}
	return dek, nil
}
