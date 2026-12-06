package contentkeys

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"scrumlr.io/server/contentcrypto"
)

// Mode is the content encryption mode of the instance.
//
//   - off: contents are stored and read as plaintext only; no encrypted data may exist.
//   - decrypt: encrypted contents can be read, new contents are written as plaintext.
//   - on: new contents are written encrypted only.
//
// Allowed changes between two starts: off→decrypt, decrypt→on, on→decrypt and decrypt→off.
type Mode string

const (
	ModeOff     Mode = "off"
	ModeDecrypt Mode = "decrypt"
	ModeOn      Mode = "on"
)

// Defaults for the zero values of Config.
const (
	DefaultCacheTTL          = 10 * time.Minute
	DefaultCacheSize         = 10_000
	DefaultHeartbeatInterval = 30 * time.Second
)

// Names of the OpenTelemetry counters of this package (meter "scrumlr.io/server/contentkeys").
const (
	metricDecryptFailures = "scrumlr.content_encryption.decrypt_failures"
	metricCacheHits       = "scrumlr.content_encryption.key_cache.hits"
	metricCacheMisses     = "scrumlr.content_encryption.key_cache.misses"
)

var (
	// ErrInvalidMode is returned by ParseMode for an unknown mode.
	ErrInvalidMode = errors.New("invalid content encryption mode")
	// ErrConflictingKeySources is returned when both the key list and a key file are configured.
	ErrConflictingKeySources = errors.New("content encryption keys and keys file are mutually exclusive")
	// ErrKeyringRequired is returned at startup when the mode needs keys but none are configured.
	ErrKeyringRequired = errors.New("content encryption mode requires content encryption keys")
	// ErrEncryptedDataPresent is returned at startup in mode off when board keys or encrypted notes exist.
	ErrEncryptedDataPresent = errors.New("encrypted content exists while content encryption is off")
	// ErrKeyVersionMissing is returned at startup when a stored board key uses a key version the keyring lacks.
	ErrKeyVersionMissing = errors.New("content encryption key version used by board keys is missing")
	// ErrWrongKey is returned at startup when a key does not match the check value stored for its version.
	ErrWrongKey = errors.New("wrong content encryption key")
	// ErrEscrowNotConfirmed is returned at startup in mode on when the escrow confirmation does not name the
	// fingerprint of the active key.
	ErrEscrowNotConfirmed = errors.New("content key escrow not confirmed")
	// ErrForbiddenModeChange is returned at startup for a mode change outside the allowed order.
	ErrForbiddenModeChange = errors.New("forbidden content encryption mode change")
	// ErrNotWriting is returned by Seal when the mode does not write encrypted contents.
	ErrNotWriting = errors.New("content encryption does not write encrypted contents in this mode")
	// ErrEncryptionOff is returned by Open in mode off.
	ErrEncryptionOff = errors.New("content encryption is off")
	// ErrBoardKeyMissing is returned by Open when the board has no data key.
	ErrBoardKeyMissing = errors.New("board has no content encryption key")
	// ErrPlaintextLocked is returned at startup in mode off or decrypt while the plaintext lock is set.
	ErrPlaintextLocked = errors.New("plaintext note texts are locked")
	// ErrClosed is returned by Seal and Open after Close.
	ErrClosed = errors.New("content key service is closed")
)

// PlaintextLockConstraint is the name of the check constraint on notes that refuses plaintext note texts once all
// notes are encrypted (set and removed by the command line). Its name is fixed, so migrations and servers know it.
const PlaintextLockConstraint = "notes_text_must_be_encrypted"

// Config configures the content encryption of the server.
//
// Keys and KeysFile are mutually exclusive; ActiveVersion names the key version for new board keys.
// EscrowConfirmed must equal the fingerprint of the active key to start in mode on.
// An empty InstanceID is replaced by a random UUID per process. Zero durations and sizes use the defaults.
type Config struct {
	Mode              Mode
	Keys              string
	KeysFile          string
	ActiveVersion     string
	EscrowConfirmed   string
	InstanceID        string
	Release           string
	CacheTTL          time.Duration
	CacheSize         int
	HeartbeatInterval time.Duration
}

// ParseMode returns the mode with the given name; an empty name is ModeOff.
func ParseMode(name string) (Mode, error) {
	switch Mode(name) {
	case "", ModeOff:
		return ModeOff, nil
	case ModeDecrypt, ModeOn:
		return Mode(name), nil
	default:
		return "", fmt.Errorf("%w %q (expected off, decrypt or on)", ErrInvalidMode, name)
	}
}

// LoadKeyring parses the keyring from Keys or from the trimmed content of KeysFile, using ActiveVersion.
// It returns nil, nil when neither is set and ErrConflictingKeySources when both are set.
// Errors never contain key material.
func LoadKeyring(cfg Config) (*contentcrypto.Keyring, error) {
	keys := cfg.Keys
	switch {
	case cfg.Keys != "" && cfg.KeysFile != "":
		return nil, ErrConflictingKeySources
	case cfg.KeysFile != "":
		content, err := os.ReadFile(cfg.KeysFile)
		if err != nil {
			// errors of os name the path and the cause, never the content
			return nil, fmt.Errorf("unable to read the content encryption keys file: %w", err)
		}
		keys = strings.TrimSpace(string(content))
		contentcrypto.Zero(content)
		if keys == "" {
			return nil, fmt.Errorf("content encryption keys file %s: %w", cfg.KeysFile, contentcrypto.ErrNoKeys)
		}
	case cfg.Keys == "":
		return nil, nil
	}
	// errors of ParseKeyring never contain key material
	return contentcrypto.ParseKeyring(keys, cfg.ActiveVersion)
}
