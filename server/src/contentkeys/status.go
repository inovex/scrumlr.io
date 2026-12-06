package contentkeys

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
// A replica is stale when its last heartbeat is older than two heartbeat intervals by the clock of the database;
// a heartbeatInterval of zero or less uses DefaultHeartbeatInterval. The report holds fingerprints, never keys.
func Status(ctx context.Context, db Database, keyring *contentcrypto.Keyring, heartbeatInterval time.Duration) (StatusReport, error) {
	if heartbeatInterval <= 0 {
		heartbeatInterval = DefaultHeartbeatInterval
	}
	report := StatusReport{}

	mode, err := db.GetMode(ctx)
	if err != nil {
		return StatusReport{}, fmt.Errorf("status: read the stored mode: %w", err)
	}
	report.Mode = mode

	if keyring != nil {
		report.KeyringVerified = true
		report.ActiveVersion = keyring.ActiveVersion()
		report.KeyringVersions = keyring.Versions()
	}

	stats, err := db.BoardKeyStats(ctx)
	if err != nil {
		return StatusReport{}, fmt.Errorf("status: read the board keys: %w", err)
	}
	for _, st := range stats {
		report.BoardKeys = append(report.BoardKeys, KEKVersionStatus{
			Version:           st.KEKVersion,
			BoardKeys:         st.BoardKeys,
			OldestCreatedAt:   st.OldestCreatedAt,
			OldestRewrappedAt: st.OldestRewrappedAt,
			Active:            report.KeyringVerified && st.KEKVersion == report.ActiveVersion,
			InKeyring:         slices.Contains(report.KeyringVersions, st.KEKVersion),
		})
	}
	slices.SortFunc(report.BoardKeys, func(a, b KEKVersionStatus) int { return compareVersions(a.Version, b.Version) })

	checks, err := db.GetKeyChecks(ctx)
	if err != nil {
		return StatusReport{}, fmt.Errorf("status: read the check values: %w", err)
	}
	report.KeyChecks, err = compareChecks(checks, keyring, report.KeyringVersions)
	if err != nil {
		return StatusReport{}, err
	}

	notes, err := db.CountNotes(ctx)
	if err != nil {
		return StatusReport{}, fmt.Errorf("status: count the notes: %w", err)
	}
	report.PlaintextNotes = notes.Plaintext
	report.EncryptedNotes = notes.Encrypted

	heartbeats, err := db.GetReplicaHeartbeats(ctx)
	if err != nil {
		return StatusReport{}, fmt.Errorf("status: read the replicas: %w", err)
	}
	report.ReplicasAgree = true
	var agreed *string
	seen := false
	for _, h := range heartbeats {
		r := ReplicaStatus{
			InstanceID:    h.InstanceID,
			Release:       h.Release,
			Mode:          h.Mode,
			Fingerprint:   h.KeyringFingerprint,
			ActiveVersion: h.ActiveKEKVersion,
			LastSeen:      h.LastSeen,
			Stale:         h.Age > 2*heartbeatInterval,
		}
		report.Replicas = append(report.Replicas, r)
		if r.Stale {
			continue
		}
		if !seen {
			agreed, seen = r.Fingerprint, true
		} else if !sameFingerprint(agreed, r.Fingerprint) {
			report.ReplicasAgree = false
		}
	}
	slices.SortFunc(report.Replicas, func(a, b ReplicaStatus) int {
		switch {
		case a.InstanceID < b.InstanceID:
			return -1
		case a.InstanceID > b.InstanceID:
			return 1
		default:
			return 0
		}
	})
	return report, nil
}

// compareChecks compares the stored check values with the keyring; a nil keyring compares nothing.
func compareChecks(checks []DatabaseKeyCheck, keyring *contentcrypto.Keyring, versions []uint32) ([]KeyCheckStatus, error) {
	var out []KeyCheckStatus
	stored := map[uint32]bool{}
	for _, c := range checks {
		stored[c.KEKVersion] = true
		status := KeyCheckStatus{Version: c.KEKVersion, StoredFingerprint: c.CheckValue}
		switch {
		case keyring == nil:
			status.State = KeyCheckNotVerified
		case !slices.Contains(versions, c.KEKVersion):
			status.State = KeyCheckMissingFromKeyring
		default:
			fp, err := keyring.Fingerprint(c.KEKVersion)
			if err != nil {
				return nil, fmt.Errorf("status: fingerprint of key version %d: %w", c.KEKVersion, err)
			}
			status.KeyringFingerprint = fp
			status.State = KeyCheckMismatch
			if fp == c.CheckValue {
				status.State = KeyCheckMatches
			}
		}
		out = append(out, status)
	}
	for _, v := range versions {
		if stored[v] {
			continue
		}
		fp, err := keyring.Fingerprint(v)
		if err != nil {
			return nil, fmt.Errorf("status: fingerprint of key version %d: %w", v, err)
		}
		out = append(out, KeyCheckStatus{Version: v, State: KeyCheckNotStored, KeyringFingerprint: fp})
	}
	slices.SortFunc(out, func(a, b KeyCheckStatus) int { return compareVersions(a.Version, b.Version) })
	return out, nil
}

func compareVersions(a, b uint32) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func sameFingerprint(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// CanRetireVersion returns nil when the key encryption key version can be removed from the keyring: it is neither
// the active version of the keyring the report was made with, nor the active version a replica that is not stale
// reports, and no board key is wrapped with it. Otherwise it returns ErrVersionActive or ErrVersionInUse.
//
// Afterwards remove the version from the keyring of every replica and destroy the key. Backups taken while board
// keys were wrapped with it stay readable with that key until they expire.
func CanRetireVersion(report StatusReport, version uint32) error {
	if report.KeyringVerified && report.ActiveVersion == version {
		return fmt.Errorf("%w: version %d is the active version of the keyring", ErrVersionActive, version)
	}
	for _, r := range report.Replicas {
		if !r.Stale && r.ActiveVersion != nil && *r.ActiveVersion == version {
			return fmt.Errorf("%w: replica %s uses version %d as its active version", ErrVersionActive, r.InstanceID, version)
		}
	}
	for _, k := range report.BoardKeys {
		if k.Version == version && k.BoardKeys > 0 {
			return fmt.Errorf("%w: %d board keys are wrapped with version %d, rewrap them first", ErrVersionInUse, k.BoardKeys, version)
		}
	}
	return nil
}
