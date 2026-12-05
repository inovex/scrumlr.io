package contentcrypto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

const keySize = 32

// fingerprintLabel is the fixed message whose HMAC under a key yields the key's fingerprint.
const fingerprintLabel = "scrumlr content key fingerprint v1"

var (
	// ErrNoKeys is returned when the key list is empty.
	ErrNoKeys = errors.New("no content encryption keys configured")
	// ErrInvalidKeyring is returned when the key list is malformed: syntax, base64, key length, version or duplicates.
	ErrInvalidKeyring = errors.New("invalid content encryption key list")
	// ErrActiveKeyMissing is returned when the active key version is missing or not configured.
	ErrActiveKeyMissing = errors.New("active content encryption key version is missing")
	// ErrKeyringClosed is returned by every operation on a closed keyring.
	ErrKeyringClosed = errors.New("content encryption keyring is closed")
	// ErrUnknownKeyVersion is returned when a key version is not part of the keyring.
	ErrUnknownKeyVersion = errors.New("unknown content encryption key version")
	// errKeyringSerialization is returned by the marshal methods of the keyring.
	errKeyringSerialization = errors.New("a content encryption keyring cannot be serialized")
)

// secretKey is key material that formats itself redacted, wherever it ends up being printed.
type secretKey []byte

func (secretKey) String() string               { return "[redacted]" }
func (secretKey) GoString() string             { return "[redacted]" }
func (secretKey) Format(f fmt.State, _ rune)   { _, _ = f.Write([]byte("[redacted]")) }
func (secretKey) MarshalText() ([]byte, error) { return nil, errKeyringSerialization }
func (secretKey) MarshalJSON() ([]byte, error) { return nil, errKeyringSerialization }

type keyEntry struct {
	version uint32
	key     secretKey
}

// Keyring holds the versioned key encryption keys. It never reveals key material:
// formatting prints only versions and fingerprints, serialization fails.
// All state lives behind a pointer, so a copied or embedded Keyring value prints no key bytes
// even where fmt cannot call its methods (unexported fields print pointers as addresses).
// A Keyring is safe for concurrent use; its zero value behaves like a closed keyring.
type Keyring struct {
	s *keyringState
}

type keyringState struct {
	mu      sync.RWMutex
	entries []keyEntry // sorted by version, ascending
	active  uint32
	closed  bool
}

// ParseKeyring parses a comma separated list of "<version>:<base64 32 byte key>" entries.
// Whitespace and line breaks around entries are ignored. Versions are positive uint32 values and unique.
// active names the version used for new wraps; it may only be empty when the list holds exactly one key.
// The same key material under two versions is accepted; the version is bound through the associated data.
func ParseKeyring(keys string, active string) (*Keyring, error) {
	trimmed := strings.TrimSpace(keys)
	if trimmed == "" {
		return nil, ErrNoKeys
	}

	var entries []keyEntry
	fail := func(err error) (*Keyring, error) {
		for _, e := range entries {
			Zero(e.key)
		}
		return nil, err
	}

	for i, raw := range strings.Split(trimmed, ",") {
		pos := i + 1
		versionText, keyText, found := strings.Cut(strings.TrimSpace(raw), ":")
		if !found {
			return fail(fmt.Errorf("%w: entry %d has no version separator", ErrInvalidKeyring, pos))
		}
		// strconv errors quote their input, so they are never wrapped.
		version, err := strconv.ParseUint(strings.TrimSpace(versionText), 10, 32)
		if err != nil || version == 0 {
			return fail(fmt.Errorf("%w: entry %d has no positive 32 bit version", ErrInvalidKeyring, pos))
		}
		v := uint32(version)
		if slices.ContainsFunc(entries, func(e keyEntry) bool { return e.version == v }) {
			return fail(fmt.Errorf("%w: version %d is listed more than once", ErrInvalidKeyring, v))
		}
		// base64 errors carry only an offset, but they are not wrapped either.
		keyText = strings.TrimSpace(keyText)
		// The decoder skips line breaks inside a value; whitespace is only allowed around entries.
		if strings.ContainsFunc(keyText, unicode.IsSpace) {
			return fail(fmt.Errorf("%w: key of version %d contains whitespace", ErrInvalidKeyring, v))
		}
		key, err := base64.StdEncoding.DecodeString(keyText)
		if err != nil {
			Zero(key)
			return fail(fmt.Errorf("%w: key of version %d is not valid base64", ErrInvalidKeyring, v))
		}
		if len(key) != keySize {
			Zero(key)
			return fail(fmt.Errorf("%w: key of version %d must be %d bytes", ErrInvalidKeyring, v, keySize))
		}
		entries = append(entries, keyEntry{version: v, key: key})
	}

	slices.SortFunc(entries, func(a, b keyEntry) int {
		switch {
		case a.version < b.version:
			return -1
		case a.version > b.version:
			return 1
		default:
			return 0
		}
	})

	activeText := strings.TrimSpace(active)
	var activeVersion uint32
	if activeText == "" {
		if len(entries) != 1 {
			return fail(fmt.Errorf("%w: %d keys are configured, the active version must be named", ErrActiveKeyMissing, len(entries)))
		}
		activeVersion = entries[0].version
	} else {
		parsed, err := strconv.ParseUint(activeText, 10, 32)
		if err != nil || parsed == 0 {
			return fail(fmt.Errorf("%w: the active version is no positive 32 bit number", ErrActiveKeyMissing))
		}
		activeVersion = uint32(parsed)
		if !slices.ContainsFunc(entries, func(e keyEntry) bool { return e.version == activeVersion }) {
			return fail(fmt.Errorf("%w: version %d is not in the key list", ErrActiveKeyMissing, activeVersion))
		}
	}

	return &Keyring{s: &keyringState{entries: entries, active: activeVersion}}, nil
}

// ActiveVersion returns the version of the key used for new wraps.
// Versions are no secret, so it keeps answering after Close.
func (k *Keyring) ActiveVersion() uint32 {
	if k.s == nil {
		return 0
	}
	k.s.mu.RLock()
	defer k.s.mu.RUnlock()
	return k.s.active
}

// Versions returns all key versions in ascending order.
// Versions are no secret, so it keeps answering after Close.
func (k *Keyring) Versions() []uint32 {
	if k.s == nil {
		return []uint32{}
	}
	k.s.mu.RLock()
	defer k.s.mu.RUnlock()
	versions := make([]uint32, len(k.s.entries))
	for i, e := range k.s.entries {
		versions[i] = e.version
	}
	return versions
}

// Has reports whether the keyring contains the given version. It reports false after Close.
func (k *Keyring) Has(v uint32) bool {
	return k.withKey(v, func([]byte) error { return nil }) == nil
}

// Fingerprint returns a stable, non-reversible check value of the key with the given version:
// the first 16 bytes of HMAC-SHA256(key, "scrumlr content key fingerprint v1"), hex encoded.
func (k *Keyring) Fingerprint(v uint32) (string, error) {
	var fp string
	err := k.withKey(v, func(key []byte) error {
		fp = keyFingerprint(key)
		return nil
	})
	if err != nil {
		return "", err
	}
	return fp, nil
}

// String returns a redacted representation with versions and fingerprints only.
func (k Keyring) String() string {
	if k.s == nil {
		return "contentcrypto.Keyring{closed}"
	}
	k.s.mu.RLock()
	defer k.s.mu.RUnlock()
	if k.s.closed {
		return "contentcrypto.Keyring{closed}"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "contentcrypto.Keyring{active: %d, keys: [", k.s.active)
	for i, e := range k.s.entries {
		if i > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%d:%s", e.version, keyFingerprint(e.key))
	}
	b.WriteString("]}")
	return b.String()
}

// GoString returns a redacted representation with versions and fingerprints only.
func (k Keyring) GoString() string {
	return k.String()
}

// Format makes every fmt verb print the redacted representation.
func (k Keyring) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(k.String()))
}

// MarshalJSON always fails: a keyring must never be serialized.
func (k Keyring) MarshalJSON() ([]byte, error) {
	return nil, errKeyringSerialization
}

// MarshalText always fails: a keyring must never be serialized.
func (k Keyring) MarshalText() ([]byte, error) {
	return nil, errKeyringSerialization
}

// Close overwrites all key bytes with zeros; every later operation that needs a key fails with ErrKeyringClosed.
// Close is idempotent.
func (k *Keyring) Close() {
	if k.s == nil {
		return
	}
	k.s.mu.Lock()
	defer k.s.mu.Unlock()
	for _, e := range k.s.entries {
		Zero(e.key)
	}
	k.s.closed = true
}

// withActiveKey runs fn with the active version and its key under one read lock.
func (k *Keyring) withActiveKey(fn func(version uint32, key []byte) error) error {
	if k.s == nil {
		return ErrKeyringClosed
	}
	k.s.mu.RLock()
	defer k.s.mu.RUnlock()
	if k.s.closed {
		return ErrKeyringClosed
	}
	e, ok := k.s.find(k.s.active)
	if !ok {
		return fmt.Errorf("%w: version %d", ErrUnknownKeyVersion, k.s.active)
	}
	return fn(e.version, e.key)
}

// withKey runs fn with the key of version v while holding the read lock, so that Close cannot
// zero the key concurrently. fn must not retain the key.
func (k *Keyring) withKey(v uint32, fn func(key []byte) error) error {
	if k.s == nil {
		return ErrKeyringClosed
	}
	k.s.mu.RLock()
	defer k.s.mu.RUnlock()
	if k.s.closed {
		return ErrKeyringClosed
	}
	e, ok := k.s.find(v)
	if !ok {
		return fmt.Errorf("%w: version %d", ErrUnknownKeyVersion, v)
	}
	return fn(e.key)
}

func (s *keyringState) find(v uint32) (keyEntry, bool) {
	for _, e := range s.entries {
		if e.version == v {
			return e, true
		}
	}
	return keyEntry{}, false
}

func keyFingerprint(key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(fingerprintLabel))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// GenerateKey returns a new random 32 byte key from crypto/rand, base64 encoded, and its fingerprint.
func GenerateKey() (base64Key string, fingerprint string, err error) {
	key := make([]byte, keySize)
	defer Zero(key)
	if _, err := rand.Read(key); err != nil {
		return "", "", fmt.Errorf("generate content encryption key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(key), keyFingerprint(key), nil
}
