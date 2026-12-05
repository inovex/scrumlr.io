// Package contentcrypto encrypts board contents (note texts and later board and column texts)
// with per-board data keys that are wrapped by versioned key encryption keys.
//
// # Keys
//
// A [Keyring] holds the key encryption keys (KEKs). It is parsed from a comma separated list of
// "<version>:<base64 32 byte key>" entries; versions are positive, unique uint32 values. The active
// version must be named whenever more than one key exists, so a rotation never activates a key
// implicitly. The same key material may appear under two versions; the version is still bound
// through the associated data. [Keyring.Fingerprint] is the first 16 bytes of
// HMAC-SHA256(key, "scrumlr content key fingerprint v1"), hex encoded: a stable, non-reversible
// check value. The keyring holds its keys as byte slices that [Keyring.Close] overwrites with zeros.
// AES-GCM instances are created per operation and never cached, so no long-lived key schedule
// outlives Close; the short-lived copy inside a cipher is left to the garbage collector.
//
// Each board has its own random 32 byte data key (DEK, [NewDataKey]). [NewLocalKeyWrapper] wraps
// it with AES-256-GCM under the active KEK. A [WrappedKey] stores the KEK version, the DEK version and
// nonce (12 bytes) || ciphertext || tag (16 bytes). The associated data of a wrapped key is
//
//	"scrumlr/board-key/v1" || boardID (16 bytes) || KEK version (uint32 big-endian) || DEK version (uint32 big-endian)
//
// Data keys returned by [NewDataKey] and [KeyWrapper.Unwrap] belong to the caller, who must
// overwrite them with [Zero] when they are no longer needed, for example on cache eviction.
//
// # Sealed values
//
// [Seal] encrypts one field of one record with AES-256-GCM under the board's DEK:
//
//	format version 0x01 (1 byte) || DEK version (uint32 big-endian) || nonce (12 bytes) || ciphertext || tag (16 bytes)
//
// The associated data binds a value to its place, so it cannot be moved to another field, board or record:
//
//	header (first 5 bytes) || len(field) (uint16 big-endian) || field || boardID (16 bytes) || recordID (16 bytes)
//
// [DataKeyVersion] reads only the header, so callers can pick the right DEK before opening.
//
// # Errors
//
//   - [ErrNoKeys], [ErrInvalidKeyring], [ErrActiveKeyMissing]: the key list cannot be parsed.
//   - [ErrKeyringClosed]: the keyring was closed.
//   - [ErrUnknownKeyVersion]: a key version is not part of the keyring.
//   - [ErrUnsupportedFormat]: a sealed value has an unknown format version or is too short.
//   - [ErrDecrypt]: everything else that prevents opening: wrong key, wrong field, board or record,
//     manipulated header or content, invalid UTF-8.
//   - [ErrEmptyPlaintext], [ErrInvalidPlaintext], [ErrInvalidDataKey], [ErrInvalidVersion], [ErrNilID],
//     [ErrInvalidField]: invalid arguments.
//
// Errors and formatted output never contain key material or parts of it; they may name key
// versions, entry positions and fingerprints. Tag checks are constant time inside crypto/cipher.
package contentcrypto
