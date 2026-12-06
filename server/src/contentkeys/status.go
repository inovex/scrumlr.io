package contentkeys

import (
	"context"
	"errors"
	"time"

	"scrumlr.io/server/contentcrypto"
)

var (
	// ErrVersionActive is returned by CanRetireVersion for the active key encryption key version.
	ErrVersionActive = errors.New("content encryption key version is active")
	// ErrVersionInUse is returned by CanRetireVersion while board keys are wrapped with the version.
	ErrVersionInUse = errors.New("content encryption key version is used by board keys")
)

// KeyCheckState is the result of comparing a stored check value with the keyring.
type KeyCheckState string

const (
	// KeyCheckMatches: the key of the keyring has the stored fingerprint.
	KeyCheckMatches KeyCheckState = "matches"
	// KeyCheckMismatch: the key of the keyring has another fingerprint than the stored one (a wrong key).
	KeyCheckMismatch KeyCheckState = "mismatch"
	// KeyCheckMissingFromKeyring: a check value is stored for a version the keyring lacks.
	KeyCheckMissingFromKeyring KeyCheckState = "missing_from_keyring"
	// KeyCheckNotStored: the keyring has a version without a stored check value.
	KeyCheckNotStored KeyCheckState = "not_stored"
	// KeyCheckNotVerified: no keyring was given, the stored check value was not compared.
	KeyCheckNotVerified KeyCheckState = "not_verified"
)

// KeyCheckStatus compares the stored check value of a key encryption key version with the keyring.
// Fingerprints are empty where they do not exist.
type KeyCheckStatus struct {
	Version            uint32
	State              KeyCheckState
	StoredFingerprint  string
	KeyringFingerprint string
}

// KEKVersionStatus describes the board keys wrapped with one key encryption key version.
// Active and InKeyring are false when no keyring was given.
type KEKVersionStatus struct {
	Version           uint32
	BoardKeys         int
	OldestCreatedAt   time.Time
	OldestRewrappedAt *time.Time
	Active            bool
	InKeyring         bool
}

// ReplicaStatus is the last heartbeat of a server instance. Stale marks a heartbeat older than two heartbeat
// intervals.
type ReplicaStatus struct {
	InstanceID    string
	Release       string
	Mode          Mode
	Fingerprint   *string
	ActiveVersion *uint32
	LastSeen      time.Time
	Stale         bool
}

// StatusReport describes the content encryption of the instance. It holds versions and fingerprints, never keys.
type StatusReport struct {
	// Mode is the stored mode.
	Mode Mode
	// KeyringVerified is true when a keyring was given; ActiveVersion and KeyringVersions describe it.
	KeyringVerified bool
	ActiveVersion   uint32
	KeyringVersions []uint32
	// BoardKeys lists the board keys per key encryption key version in ascending order.
	BoardKeys []KEKVersionStatus
	// KeyChecks lists the stored check values and the keyring versions in ascending order of the version.
	KeyChecks []KeyCheckStatus
	// PlaintextNotes and EncryptedNotes count the notes by their stored form.
	PlaintextNotes int
	EncryptedNotes int
	// Replicas lists the heartbeats ordered by instance id.
	Replicas []ReplicaStatus
	// ReplicasAgree is true when all replicas that are not stale report the same keyring fingerprint.
	ReplicasAgree bool
}

// Status reports the stored mode, the board keys per key encryption key version, the stored check values compared
// with keyring, the notes per stored form and the replicas. keyring may be nil; then nothing is compared with it.
// A heartbeatInterval of zero or less uses DefaultHeartbeatInterval.
func Status(ctx context.Context, db Database, keyring *contentcrypto.Keyring, heartbeatInterval time.Duration) (StatusReport, error) {
	panic("not implemented")
}

// CanRetireVersion returns nil when the key encryption key version can be removed from the keyring.
func CanRetireVersion(report StatusReport, version uint32) error {
	panic("not implemented")
}
