package contentkeys

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

// statusData is what the database answers to Status.
type statusData struct {
	mode       Mode
	stats      []DatabaseKEKVersionStats
	checks     []DatabaseKeyCheck
	notes      DatabaseNoteCounts
	heartbeats []DatabaseReplicaHeartbeat
}

func newStatusDB(t *testing.T, d statusData) *MockDatabase {
	t.Helper()
	db := NewMockDatabase(t)
	db.EXPECT().StatusSnapshot(mock.Anything).Return(DatabaseStatusSnapshot{
		Mode: d.mode, BoardKeys: d.stats, KeyChecks: d.checks, Notes: d.notes, Heartbeats: d.heartbeats,
	}, nil).Once()
	return db
}

func ptr[T any](v T) *T { return &v }

func statusRing(t *testing.T, k testKeys, active uint32, versions ...uint32) *contentcrypto.Keyring {
	t.Helper()
	var parts []string
	for _, v := range versions {
		parts = append(parts, fmt.Sprintf("%d:%s", v, k.raw[v]))
	}
	ring, err := contentcrypto.ParseKeyring(joinComma(parts), fmt.Sprint(active))
	require.NoError(t, err)
	t.Cleanup(ring.Close)
	return ring
}

func TestStatusReportsEveryPart(t *testing.T) {
	keys := newTestKeys(t, 1, 2, 3)
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rewrapped := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	fp2 := keys.fingerprints[2]
	db := newStatusDB(t, statusData{
		mode: ModeOn,
		stats: []DatabaseKEKVersionStats{
			{KEKVersion: 1, BoardKeys: 4, OldestCreatedAt: created},
			{KEKVersion: 2, BoardKeys: 7, OldestCreatedAt: created.Add(time.Hour), OldestRewrappedAt: &rewrapped},
		},
		checks: []DatabaseKeyCheck{
			{KEKVersion: 1, CheckValue: keys.fingerprints[1]},
			{KEKVersion: 3, CheckValue: keys.fingerprints[3]},
		},
		notes: DatabaseNoteCounts{Plaintext: 12, Encrypted: 30},
		heartbeats: []DatabaseReplicaHeartbeat{
			{InstanceID: "a", Release: "2.0.0", Mode: ModeOn, KeyringFingerprint: &fp2, ActiveKEKVersion: ptr(uint32(2)), LastSeen: created, Age: 10 * time.Second},
			{InstanceID: "b", Release: "2.0.0", Mode: ModeOn, KeyringFingerprint: ptr(fp2), ActiveKEKVersion: ptr(uint32(2)), LastSeen: created, Age: 20 * time.Second},
			{InstanceID: "old", Release: "1.9.0", Mode: ModeDecrypt, LastSeen: created, Age: time.Hour},
		},
	})

	report, err := Status(context.Background(), db, statusRing(t, keys, 2, 1, 2), 30*time.Second)

	require.NoError(t, err)
	assert.Equal(t, ModeOn, report.Mode)
	assert.True(t, report.KeyringVerified)
	assert.Equal(t, uint32(2), report.ActiveVersion)
	assert.Equal(t, []uint32{1, 2}, report.KeyringVersions)
	assert.Equal(t, []KEKVersionStatus{
		{Version: 1, BoardKeys: 4, OldestCreatedAt: created, InKeyring: true},
		{Version: 2, BoardKeys: 7, OldestCreatedAt: created.Add(time.Hour), OldestRewrappedAt: &rewrapped, InKeyring: true, Active: true},
	}, report.BoardKeys)
	assert.Equal(t, []KeyCheckStatus{
		{Version: 1, State: KeyCheckMatches, StoredFingerprint: keys.fingerprints[1], KeyringFingerprint: keys.fingerprints[1]},
		{Version: 2, State: KeyCheckNotStored, KeyringFingerprint: keys.fingerprints[2]},
		{Version: 3, State: KeyCheckMissingFromKeyring, StoredFingerprint: keys.fingerprints[3]},
	}, report.KeyChecks)
	assert.Equal(t, 12, report.PlaintextNotes)
	assert.Equal(t, 30, report.EncryptedNotes)
	require.Len(t, report.Replicas, 3)
	assert.Equal(t, ReplicaStatus{InstanceID: "a", Release: "2.0.0", Mode: ModeOn, Fingerprint: &fp2, ActiveVersion: ptr(uint32(2)), LastSeen: created}, report.Replicas[0])
	assert.False(t, report.Replicas[1].Stale)
	assert.True(t, report.Replicas[2].Stale, "a heartbeat older than two intervals is stale")
	assert.Equal(t, 2, report.LiveReplicas)
	assert.True(t, report.ReplicasAgree, "a stale replica with another keyring does not count")
}

func TestStatusDetectsAWrongKeyForAStoredCheckValue(t *testing.T) {
	keys := newTestKeys(t, 1)
	other := newTestKeys(t, 1)
	db := newStatusDB(t, statusData{mode: ModeOn, checks: []DatabaseKeyCheck{{KEKVersion: 1, CheckValue: other.fingerprints[1]}}})

	report, err := Status(context.Background(), db, statusRing(t, keys, 1, 1), 0)

	require.NoError(t, err)
	require.Len(t, report.KeyChecks, 1)
	assert.Equal(t, KeyCheckMismatch, report.KeyChecks[0].State)
	assert.Equal(t, other.fingerprints[1], report.KeyChecks[0].StoredFingerprint)
	assert.Equal(t, keys.fingerprints[1], report.KeyChecks[0].KeyringFingerprint)
}

func TestStatusDetectsReplicasWithDifferentKeyrings(t *testing.T) {
	tests := []struct {
		name  string
		other *string
		agree bool
	}{
		{name: "same fingerprint", other: ptr("0123456789abcdef0123456789abcdef"), agree: true},
		{name: "different fingerprint", other: ptr("ffffffffffffffffffffffffffffffff"), agree: false},
		{name: "a replica without keyring", other: nil, agree: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newStatusDB(t, statusData{mode: ModeOn, heartbeats: []DatabaseReplicaHeartbeat{
				{InstanceID: "a", Mode: ModeOn, KeyringFingerprint: ptr("0123456789abcdef0123456789abcdef"), Age: time.Second},
				{InstanceID: "b", Mode: ModeOn, KeyringFingerprint: tt.other, Age: time.Second},
			}})

			report, err := Status(context.Background(), db, nil, time.Minute)

			require.NoError(t, err)
			assert.Equal(t, tt.agree, report.ReplicasAgree)
		})
	}
}

func TestStatusDoesNotReportAgreementWithoutLiveReplicas(t *testing.T) {
	tests := []struct {
		name       string
		heartbeats []DatabaseReplicaHeartbeat
	}{
		{name: "no replica reported", heartbeats: nil},
		{name: "only stale replicas", heartbeats: []DatabaseReplicaHeartbeat{
			{InstanceID: "a", Mode: ModeOn, KeyringFingerprint: ptr("0123456789abcdef0123456789abcdef"), Age: time.Hour},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newStatusDB(t, statusData{mode: ModeOn, heartbeats: tt.heartbeats})

			report, err := Status(context.Background(), db, nil, 0)

			require.NoError(t, err)
			assert.Equal(t, 0, report.LiveReplicas)
			assert.False(t, report.ReplicasAgree)
		})
	}
}

func TestStatusMarksReplicasStaleAfterTwoHeartbeatIntervals(t *testing.T) {
	tests := []struct {
		name     string
		interval time.Duration
		age      time.Duration
		stale    bool
	}{
		{name: "within two intervals", interval: 30 * time.Second, age: 59 * time.Second, stale: false},
		{name: "exactly two intervals", interval: 30 * time.Second, age: 60 * time.Second, stale: false},
		{name: "beyond two intervals", interval: 30 * time.Second, age: 61 * time.Second, stale: true},
		{name: "configured interval", interval: 5 * time.Minute, age: 9 * time.Minute, stale: false},
		{name: "default interval", interval: 0, age: 2*DefaultHeartbeatInterval + time.Second, stale: true},
		{name: "default interval, fresh", interval: 0, age: DefaultHeartbeatInterval, stale: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newStatusDB(t, statusData{mode: ModeOff, heartbeats: []DatabaseReplicaHeartbeat{{InstanceID: "a", Mode: ModeOff, Age: tt.age}}})

			report, err := Status(context.Background(), db, nil, tt.interval)

			require.NoError(t, err)
			require.Len(t, report.Replicas, 1)
			assert.Equal(t, tt.stale, report.Replicas[0].Stale)
		})
	}
}

func TestStatusWithoutKeyringListsStoredCheckValuesUnverified(t *testing.T) {
	db := newStatusDB(t, statusData{
		mode:   ModeDecrypt,
		stats:  []DatabaseKEKVersionStats{{KEKVersion: 1, BoardKeys: 2}},
		checks: []DatabaseKeyCheck{{KEKVersion: 1, CheckValue: "0123456789abcdef0123456789abcdef"}},
	})

	report, err := Status(context.Background(), db, nil, 0)

	require.NoError(t, err)
	assert.False(t, report.KeyringVerified)
	assert.Equal(t, uint32(0), report.ActiveVersion)
	assert.Empty(t, report.KeyringVersions)
	assert.Equal(t, []KEKVersionStatus{{Version: 1, BoardKeys: 2}}, report.BoardKeys)
	assert.Equal(t, []KeyCheckStatus{{Version: 1, State: KeyCheckNotVerified, StoredFingerprint: "0123456789abcdef0123456789abcdef"}}, report.KeyChecks)
}

func TestStatusNeverContainsKeyMaterial(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	db := newStatusDB(t, statusData{
		mode:   ModeOn,
		stats:  []DatabaseKEKVersionStats{{KEKVersion: 1, BoardKeys: 1}},
		checks: []DatabaseKeyCheck{{KEKVersion: 1, CheckValue: keys.fingerprints[1]}},
	})

	report, err := Status(context.Background(), db, statusRing(t, keys, 2, 1, 2), 0)

	require.NoError(t, err)
	text := fmt.Sprintf("%+v %#v", report, report)
	for _, secret := range keys.secrets() {
		assert.NotContains(t, text, secret)
	}
}

func TestStatusReportsDatabaseErrors(t *testing.T) {
	failure := errors.New("connection lost")
	db := NewMockDatabase(t)
	db.EXPECT().StatusSnapshot(mock.Anything).Return(DatabaseStatusSnapshot{}, failure)

	_, err := Status(context.Background(), db, nil, 0)

	assert.ErrorIs(t, err, failure)
}

func TestCanRetireVersion(t *testing.T) {
	report := StatusReport{
		KeyringVerified: true,
		ActiveVersion:   3,
		KeyringVersions: []uint32{1, 2, 3, 4, 5},
		BoardKeys: []KEKVersionStatus{
			{Version: 2, BoardKeys: 5},
			{Version: 3, BoardKeys: 9, Active: true},
		},
		Replicas: []ReplicaStatus{
			{InstanceID: "fresh", ActiveVersion: ptr(uint32(4))},
			{InstanceID: "gone", ActiveVersion: ptr(uint32(5)), Stale: true},
		},
	}
	tests := []struct {
		name     string
		version  uint32
		want     error
		warnings []string
	}{
		{name: "active in the keyring", version: 3, want: ErrVersionActive},
		{name: "active in a running replica", version: 4, want: ErrVersionActive},
		{name: "still used by board keys", version: 2, want: ErrVersionInUse},
		{name: "neither active nor used", version: 1, want: nil},
		{name: "only active in a stale replica", version: 5, want: nil, warnings: []string{"gone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check, err := CanRetireVersion(report, tt.version)
			if tt.want != nil {
				assert.ErrorIs(t, err, tt.want)
				return
			}
			require.NoError(t, err)
			require.Len(t, check.Warnings, len(tt.warnings))
			for i, w := range tt.warnings {
				assert.Contains(t, check.Warnings[i], w, "the warning names the stale replica")
			}
		})
	}
}

func TestCanRetireVersionWithoutKeyringStillProtectsUsedVersions(t *testing.T) {
	report := StatusReport{BoardKeys: []KEKVersionStatus{{Version: 1, BoardKeys: 1}}}

	_, err := CanRetireVersion(report, 1)
	assert.ErrorIs(t, err, ErrVersionInUse)
	_, err = CanRetireVersion(report, 2)
	assert.NoError(t, err)
}

func TestReplicas_MarksReplicasOlderThanTwoIntervalsAsStale(t *testing.T) {
	db, store := newFakeDB(t, ModeOn)
	fp := "0123456789abcdef0123456789abcdef"
	store.heartbeats = []DatabaseReplicaHeartbeat{
		{InstanceID: "b", Mode: ModeDecrypt, Age: 61 * time.Second},
		{InstanceID: "a", Mode: ModeOn, KeyringFingerprint: &fp, Age: 59 * time.Second},
	}

	replicas, err := Replicas(context.Background(), db, 30*time.Second)

	require.NoError(t, err)
	require.Len(t, replicas, 2)
	assert.Equal(t, "a", replicas[0].InstanceID, "ordered by instance id")
	assert.False(t, replicas[0].Stale)
	assert.Equal(t, &fp, replicas[0].Fingerprint)
	assert.Equal(t, "b", replicas[1].InstanceID)
	assert.True(t, replicas[1].Stale)
	assert.Equal(t, ModeDecrypt, replicas[1].Mode)
}
