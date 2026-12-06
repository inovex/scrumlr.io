package contentkeys

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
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
	// LiveReplicas is the number of replicas that are not stale.
	LiveReplicas int
	// ReplicasAgree is true when at least one replica is live and all live replicas report the same keyring
	// fingerprint.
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

	snapshot, err := db.StatusSnapshot(ctx)
	if err != nil {
		return StatusReport{}, fmt.Errorf("status: read the database: %w", err)
	}
	report.Mode = snapshot.Mode

	if keyring != nil {
		report.KeyringVerified = true
		report.ActiveVersion = keyring.ActiveVersion()
		report.KeyringVersions = keyring.Versions()
	}

	for _, st := range snapshot.BoardKeys {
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

	report.KeyChecks, err = compareChecks(snapshot.KeyChecks, keyring, report.KeyringVersions)
	if err != nil {
		return StatusReport{}, err
	}

	report.PlaintextNotes = snapshot.Notes.Plaintext
	report.EncryptedNotes = snapshot.Notes.Encrypted

	heartbeats := snapshot.Heartbeats
	report.ReplicasAgree = true
	var agreed *string
	seen := false
	for _, h := range heartbeats {
		r := replicaStatus(h, heartbeatInterval)
		report.Replicas = append(report.Replicas, r)
		if r.Stale {
			continue
		}
		report.LiveReplicas++
		if !seen {
			agreed, seen = r.Fingerprint, true
		} else if !sameFingerprint(agreed, r.Fingerprint) {
			report.ReplicasAgree = false
		}
	}
	if report.LiveReplicas == 0 {
		// without a live replica there is nothing that agrees
		report.ReplicasAgree = false
	}
	slices.SortFunc(report.Replicas, compareReplicas)
	return report, nil
}

// isStale reports whether a heartbeat of the given age is older than two heartbeat intervals.
func isStale(age, heartbeatInterval time.Duration) bool {
	return age > 2*heartbeatInterval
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

// RetireCheck holds the warnings of CanRetireVersion, which do not prevent retiring a version.
type RetireCheck struct {
	Warnings []string
}

// CanRetireVersion returns no error when the key encryption key version can be removed from the keyring: it is
// neither the active version of the keyring the report was made with, nor the active version a replica that is not
// stale reports, and no board key is wrapped with it. Otherwise it returns ErrVersionActive or ErrVersionInUse.
// Stale replicas that last reported the version as active do not prevent it; each one is named in a warning of the
// returned RetireCheck, because it may still run unnoticed.
func CanRetireVersion(report StatusReport, version uint32) (RetireCheck, error) {
	var check RetireCheck
	if report.KeyringVerified && report.ActiveVersion == version {
		return check, fmt.Errorf("%w: version %d is the active version of the keyring", ErrVersionActive, version)
	}
	for _, r := range report.Replicas {
		if r.ActiveVersion == nil || *r.ActiveVersion != version {
			continue
		}
		if !r.Stale {
			return RetireCheck{}, fmt.Errorf("%w: replica %s uses version %d as its active version", ErrVersionActive, r.InstanceID, version)
		}
		check.Warnings = append(check.Warnings, fmt.Sprintf(
			"replica %s last reported version %d as its active version at %s; make sure it no longer runs",
			r.InstanceID, version, r.LastSeen.Format(time.RFC3339)))
	}
	for _, k := range report.BoardKeys {
		if k.Version == version && k.BoardKeys > 0 {
			return RetireCheck{}, fmt.Errorf("%w: %d board keys are wrapped with version %d, rewrap them first", ErrVersionInUse, k.BoardKeys, version)
		}
	}
	return check, nil
}

// Replicas returns the heartbeats of the replicas ordered by instance id, with Stale set for heartbeats older than two
// heartbeat intervals (DefaultHeartbeatInterval when zero or less) by the clock of the database.
func Replicas(ctx context.Context, db Database, heartbeatInterval time.Duration) ([]ReplicaStatus, error) {
	if heartbeatInterval <= 0 {
		heartbeatInterval = DefaultHeartbeatInterval
	}
	heartbeats, err := db.GetReplicaHeartbeats(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to read the replicas: %w", err)
	}
	replicas := make([]ReplicaStatus, 0, len(heartbeats))
	for _, h := range heartbeats {
		replicas = append(replicas, replicaStatus(h, heartbeatInterval))
	}
	slices.SortFunc(replicas, compareReplicas)
	return replicas, nil
}

func replicaStatus(h DatabaseReplicaHeartbeat, heartbeatInterval time.Duration) ReplicaStatus {
	return ReplicaStatus{
		InstanceID:    h.InstanceID,
		Release:       h.Release,
		Mode:          h.Mode,
		Fingerprint:   h.KeyringFingerprint,
		ActiveVersion: h.ActiveKEKVersion,
		LastSeen:      h.LastSeen,
		Stale:         isStale(h.Age, heartbeatInterval),
	}
}

func compareReplicas(a, b ReplicaStatus) int {
	return strings.Compare(a.InstanceID, b.InstanceID)
}
