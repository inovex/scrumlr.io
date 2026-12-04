package auditlog

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// captureInsert expects a single Insert and returns the stored row after the call.
func captureInsert(db *MockDatabase) *DatabaseEntry {
	var stored DatabaseEntry
	db.EXPECT().Insert(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, row DatabaseEntry) (DatabaseEntry, error) {
			stored = row
			return row, nil
		}).Once()
	return &stored
}

func TestWriter_Write_StoresAllFieldsOfTheEntry(t *testing.T) {
	db := NewMockDatabase(t)
	stored := captureInsert(db)
	actor := uuid.New()
	target := uuid.New()
	// labels, reason codes and ticket references are only allowed for deletions
	entry := Entry{
		Action:     ActionUserDeleted,
		Actor:      Actor{Type: ActorTypeAdmin, ID: &actor, Label: new("Ada")},
		Target:     &Target{Type: TargetTypeUser, ID: target.String()},
		ReasonCode: new(ReasonAbuse),
		TicketRef:  new("DSR-118"),
		Details:    UserDeletedDetails{Receipt: DeletionReceipt{UserID: target}},
	}

	_, err := NewWriter(db).Write(t.Context(), entry)

	require.NoError(t, err)
	assert.Equal(t, ActorTypeAdmin, stored.ActorType)
	assert.Equal(t, &actor, stored.ActorID)
	assert.Equal(t, new("Ada"), stored.ActorLabel)
	assert.Equal(t, ActionUserDeleted, stored.Action)
	require.NotNil(t, stored.TargetType)
	assert.Equal(t, TargetTypeUser, *stored.TargetType)
	require.NotNil(t, stored.TargetID)
	assert.Equal(t, target.String(), *stored.TargetID)
	assert.Equal(t, new(ReasonAbuse), stored.ReasonCode)
	assert.Equal(t, new("DSR-118"), stored.TicketRef)
}

func TestWriter_Write_OutcomeDefaultsToSuccess(t *testing.T) {
	db := NewMockDatabase(t)
	stored := captureInsert(db)

	_, err := NewWriter(db).Write(t.Context(), validEntry())
	require.NoError(t, err)

	assert.Equal(t, OutcomeSuccess, stored.Outcome)
}

func TestWriter_Write_KeepsDeniedOutcome(t *testing.T) {
	db := NewMockDatabase(t)
	stored := captureInsert(db)
	user := uuid.New()
	entry := Entry{
		Action:  ActionAccessDenied,
		Actor:   Actor{Type: ActorTypeAdmin, ID: &user},
		Outcome: OutcomeDenied,
		Details: AccessDeniedDetails{Method: "GET", Route: "/admin/settings"},
	}

	_, err := NewWriter(db).Write(t.Context(), entry)
	require.NoError(t, err)

	assert.Equal(t, OutcomeDenied, stored.Outcome)
	assert.Nil(t, stored.TargetType, "entries without target store neither type nor id")
	assert.Nil(t, stored.TargetID)
}

func TestWriter_Write_CommandLineActorHasNoId(t *testing.T) {
	db := NewMockDatabase(t)
	stored := captureInsert(db)
	entry := Entry{
		Action:  ActionAdminRevoked,
		Actor:   Actor{Type: ActorTypeCLI},
		Target:  &Target{Type: TargetTypeUser, ID: uuid.New().String()},
		Details: NoDetails{},
	}

	_, err := NewWriter(db).Write(t.Context(), entry)
	require.NoError(t, err)

	assert.Equal(t, ActorTypeCLI, stored.ActorType)
	assert.Nil(t, stored.ActorID)
}

func TestWriter_Write_StoresOnlyTheTypedDetailsOfTheAction(t *testing.T) {
	actor := uuid.New()
	admin := Actor{Type: ActorTypeAdmin, ID: &actor}

	tests := []struct {
		name     string
		entry    Entry
		expected string
	}{
		{
			name: "settings updated",
			entry: Entry{Action: ActionSettingsUpdated, Actor: admin, Target: &Target{Type: TargetTypeSetting, ID: "anonymousJoinEnabled"},
				Details: SettingsUpdatedDetails{Key: "anonymousJoinEnabled", OldValue: json.RawMessage(`true`), NewValue: json.RawMessage(`false`)}},
			expected: `{"key":"anonymousJoinEnabled","oldValue":true,"newValue":false}`,
		},
		{
			name: "settings updated with a list value",
			entry: Entry{Action: ActionSettingsUpdated, Actor: admin, Target: &Target{Type: TargetTypeSetting, ID: "allowedAccessPolicies"},
				Details: SettingsUpdatedDetails{Key: "allowedAccessPolicies", OldValue: json.RawMessage(`["PUBLIC"]`), NewValue: json.RawMessage(`["PUBLIC","BY_INVITE"]`)}},
			expected: `{"key":"allowedAccessPolicies","oldValue":["PUBLIC"],"newValue":["PUBLIC","BY_INVITE"]}`,
		},
		{
			name: "provider created",
			entry: Entry{Action: ActionProviderCreated, Actor: admin, Target: &Target{Type: TargetTypeProvider, ID: uuid.New().String()},
				Details: ProviderDetails{Slug: "company-sso", Type: "OIDC"}},
			expected: `{"slug":"company-sso","type":"OIDC"}`,
		},
		{
			name: "provider disabled",
			entry: Entry{Action: ActionProviderDisabled, Actor: admin, Target: &Target{Type: TargetTypeProvider, ID: "google"},
				Details: ProviderToggleDetails{Slug: "google"}},
			expected: `{"slug":"google"}`,
		},
		{
			name: "template updated",
			entry: Entry{Action: ActionTemplateUpdated, Actor: admin, Target: &Target{Type: TargetTypeTemplate, ID: uuid.New().String()},
				Details: TemplateDetails{ColumnCount: 3}},
			expected: `{"columnCount":3}`,
		},
		{
			name: "admin granted",
			entry: Entry{Action: ActionAdminGranted, Actor: admin, Target: &Target{Type: TargetTypeUser, ID: uuid.New().String()},
				Details: NoDetails{}},
			expected: `{}`,
		},
		{
			name: "user searched",
			entry: Entry{Action: ActionUserSearched, Actor: admin,
				Details: UserSearchedDetails{MatchedBy: []string{"name"}, ResultCount: 2}},
			expected: `{"matchedBy":["name"],"resultCount":2}`,
		},
		{
			name: "access denied",
			entry: Entry{Action: ActionAccessDenied, Actor: admin, Outcome: OutcomeDenied,
				Details: AccessDeniedDetails{Method: "PUT", Route: "/admin/settings"}},
			expected: `{"method":"PUT","route":"/admin/settings"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := NewMockDatabase(t)
			stored := captureInsert(db)

			_, err := NewWriter(db).Write(t.Context(), tt.entry)
			require.NoError(t, err)

			assert.JSONEq(t, tt.expected, string(stored.Details))
		})
	}
}

func TestWriter_Write_RejectsInvalidEntriesWithoutStoringThem(t *testing.T) {
	// the database mock has no expectations: storing anything fails the test
	db := NewMockDatabase(t)
	entry := validEntry()
	entry.Details = ProviderDetails{Slug: "company-sso", Type: "OIDC"}

	_, err := NewWriter(db).Write(t.Context(), entry)

	assert.ErrorIs(t, err, ErrInvalidEntry)
}

func TestWriter_Write_ReturnsStorageErrors(t *testing.T) {
	db := NewMockDatabase(t)
	dbErr := errors.New("connection lost")
	db.EXPECT().Insert(mock.Anything, mock.Anything).Return(DatabaseEntry{}, dbErr)

	_, err := NewWriter(db).Write(t.Context(), validEntry())

	assert.ErrorIs(t, err, dbErr)
}

func TestWriter_WriteTx_StoresWithinTheTransactionOfTheCaller(t *testing.T) {
	db := NewMockDatabase(t)
	tx := &bun.Tx{}
	var used bun.IDB
	var stored DatabaseEntry
	db.EXPECT().InsertTx(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, idb bun.IDB, row DatabaseEntry) (DatabaseEntry, error) {
			used = idb
			stored = row
			return row, nil
		}).Once()
	entry := validEntry()

	_, err := NewWriter(db).WriteTx(t.Context(), tx, entry)

	require.NoError(t, err)
	assert.Same(t, tx, used, "the entry must be written with the transaction of the caller")
	assert.Equal(t, ActionAdminGranted, stored.Action)
	assert.Equal(t, entry.Actor.ID, stored.ActorID)
}

func TestWriter_WriteTx_RejectsInvalidEntriesWithoutStoringThem(t *testing.T) {
	db := NewMockDatabase(t)
	entry := validEntry()
	entry.Action = "user.anonymized"

	_, err := NewWriter(db).WriteTx(t.Context(), &bun.Tx{}, entry)

	assert.ErrorIs(t, err, ErrInvalidEntry)
}

func TestWriter_WriteTx_ReturnsStorageErrors(t *testing.T) {
	db := NewMockDatabase(t)
	dbErr := errors.New("serialization failure")
	db.EXPECT().InsertTx(mock.Anything, mock.Anything, mock.Anything).Return(DatabaseEntry{}, dbErr)

	_, err := NewWriter(db).WriteTx(t.Context(), &bun.Tx{}, validEntry())

	assert.ErrorIs(t, err, dbErr)
}

func TestWriteBestEffort_WritesTheEntry(t *testing.T) {
	writer := NewMockWriter(t)
	entry := validEntry()
	writer.EXPECT().Write(mock.Anything, entry).Return(uuid.New(), nil).Once()

	WriteBestEffort(t.Context(), writer, entry)
}

func TestWriteBestEffort_SwallowsWriteFailures(t *testing.T) {
	writer := NewMockWriter(t)
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.Nil(), errors.New("connection lost")).Once()

	assert.NotPanics(t, func() { WriteBestEffort(t.Context(), writer, validEntry()) })
}

func TestWriteBestEffort_WithoutWriterWritesNothing(t *testing.T) {
	assert.NotPanics(t, func() { WriteBestEffort(t.Context(), nil, validEntry()) })
}

// This is the only test of the package that sets the global meter provider.
func TestWriteBestEffort_CountsFailuresInAuditWriteFailures(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	otel.SetMeterProvider(provider)

	writer := NewMockWriter(t)
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.Nil(), errors.New("connection lost")).Twice()

	WriteBestEffort(t.Context(), writer, validEntry())
	WriteBestEffort(t.Context(), writer, validEntry())

	var collected metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &collected))
	var total int64
	found := false
	for _, scope := range collected.ScopeMetrics {
		for _, m := range scope.Metrics {
			if !strings.Contains(m.Name, "audit_write_failures") {
				continue
			}
			found = true
			sum, ok := m.Data.(metricdata.Sum[int64])
			require.True(t, ok, "audit_write_failures is an integer counter")
			for _, point := range sum.DataPoints {
				total += point.Value
			}
		}
	}
	require.True(t, found, "no metric named audit_write_failures was recorded")
	assert.Equal(t, int64(2), total)
}

func TestWriter_Write_ReturnsTheIdOfTheStoredEntry(t *testing.T) {
	db := NewMockDatabase(t)
	storedID := uuid.New()
	db.EXPECT().Insert(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, row DatabaseEntry) (DatabaseEntry, error) {
			row.ID = storedID
			return row, nil
		}).Once()

	id, err := NewWriter(db).Write(t.Context(), validEntry())

	require.NoError(t, err)
	assert.Equal(t, storedID, id, "the receipt of a deletion refers to this id")
}

func TestWriter_WriteTx_ReturnsTheIdOfTheStoredEntry(t *testing.T) {
	db := NewMockDatabase(t)
	storedID := uuid.New()
	db.EXPECT().InsertTx(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ bun.IDB, row DatabaseEntry) (DatabaseEntry, error) {
			row.ID = storedID
			return row, nil
		}).Once()

	id, err := NewWriter(db).WriteTx(t.Context(), &bun.Tx{}, validEntry())

	require.NoError(t, err)
	assert.Equal(t, storedID, id)
}

func TestWriter_FailedWritesReturnNoId(t *testing.T) {
	db := NewMockDatabase(t)
	db.EXPECT().Insert(mock.Anything, mock.Anything).Return(DatabaseEntry{ID: uuid.New()}, errors.New("connection lost")).Once()
	invalid := validEntry()
	invalid.Details = nil

	failedID, err := NewWriter(db).Write(t.Context(), validEntry())
	require.Error(t, err)
	invalidID, err := NewWriter(db).Write(t.Context(), invalid)
	require.Error(t, err)

	assert.Equal(t, uuid.UUID{}, failedID)
	assert.Equal(t, uuid.UUID{}, invalidID)
}

func TestWriter_Write_StoresTheSignedInUserOfADeniedAccess(t *testing.T) {
	db := NewMockDatabase(t)
	stored := captureInsert(db)
	user := uuid.New()

	_, err := NewWriter(db).Write(t.Context(), AccessDenied(user, "GET", "/admin/settings"))

	require.NoError(t, err)
	assert.Equal(t, ActorTypeUser, stored.ActorType)
	assert.Equal(t, &user, stored.ActorID)
	assert.Equal(t, OutcomeDenied, stored.Outcome)
}

func TestWriter_WriteTx_StoresDeletionsAndTransfersWithTypedReceiptsWithoutAuditId(t *testing.T) {
	tests := []struct {
		entry    Entry
		expected map[string]any
	}{
		{entry: validUserDeletion(), expected: map[string]any{"receipt": map[string]any{
			"userId": "", "accountType": "GOOGLE", "providerName": nil, "deletedAt": "2026-12-04T10:00:00.123456Z", "actorLabel": "Ada",
			"reasonCode": "DATA_SUBJECT_REQUEST", "ticketRef": nil,
			"counts":        map[string]any{"notes": 0.0, "votes": 0.0, "reactions": 0.0, "templates": 0.0, "foreignVotesOnNotes": 0.0, "foreignReactionsOnNotes": 0.0},
			"boardsDeleted": []any{}, "boardsTransferred": []any{}, "boardsLeft": 0.0,
			"backupNotice": map[string]any{"key": "", "days": nil},
		}}},
		{entry: validBoardDeletion(), expected: map[string]any{"causedByUser": nil, "receipt": map[string]any{
			"boardId": "", "deletedAt": "2026-12-04T10:00:00.123456Z", "actorLabel": "Ada", "reasonCode": "DATA_SUBJECT_REQUEST", "ticketRef": nil,
			"counts":       map[string]any{"notes": 0.0, "participants": 0.0},
			"backupNotice": map[string]any{"key": "", "days": nil},
		}}},
		{entry: validOwnerTransfer(), expected: map[string]any{
			"newOwnerId": "", "previousOwnerId": "", "previousOwner": "DEMOTE_TO_MODERATOR", "causedByUser": nil,
		}},
	}

	for _, tt := range tests {
		t.Run(string(tt.entry.Action), func(t *testing.T) {
			db := NewMockDatabase(t)
			var stored DatabaseEntry
			db.EXPECT().InsertTx(mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, _ bun.IDB, row DatabaseEntry) (DatabaseEntry, error) {
					stored = row
					return row, nil
				}).Once()

			_, err := NewWriter(db).WriteTx(t.Context(), &bun.Tx{}, tt.entry)

			require.NoError(t, err)
			assert.Equal(t, tt.entry.Action, stored.Action)
			var details map[string]any
			require.NoError(t, json.Unmarshal(stored.Details, &details))
			fillIDs(tt.expected, details)
			assert.Equal(t, tt.expected, details)
			if receipt, ok := details["receipt"].(map[string]any); ok {
				assert.NotContains(t, receipt, "auditId", "the id of the entry is added when the receipt is read")
			}
		})
	}
}

// fillIDs copies generated ids from actual into the empty string placeholders of expected.
func fillIDs(expected, actual map[string]any) {
	for key, value := range expected {
		switch v := value.(type) {
		case string:
			if v == "" {
				expected[key] = actual[key]
			}
		case map[string]any:
			if nested, ok := actual[key].(map[string]any); ok {
				fillIDs(v, nested)
			}
		}
	}
}

func TestWriter_Write_TrimsTicketReferences(t *testing.T) {
	db := NewMockDatabase(t)
	stored := captureInsert(db)
	entry := validUserDeletion()
	entry.TicketRef = new("  DSR-118 \n")

	_, err := NewWriter(db).Write(t.Context(), entry)

	require.NoError(t, err)
	assert.Equal(t, new("DSR-118"), stored.TicketRef)
}

func TestWriter_Write_RejectsTicketReferencesWithControlCharacters(t *testing.T) {
	db := NewMockDatabase(t)
	entry := validUserDeletion()
	entry.TicketRef = new(" DSR\x00118 ")

	_, err := NewWriter(db).Write(t.Context(), entry)

	assert.ErrorIs(t, err, ErrInvalidEntry)
}

func TestWriter_Write_StoresEvenIfTheRequestWasCancelled(t *testing.T) {
	db := NewMockDatabase(t)
	var usedErr error
	var deadline time.Time
	var hasDeadline bool
	db.EXPECT().Insert(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, row DatabaseEntry) (DatabaseEntry, error) {
			usedErr = ctx.Err()
			deadline, hasDeadline = ctx.Deadline()
			return row, nil
		}).Once()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := NewWriter(db).Write(ctx, validEntry())

	require.NoError(t, err)
	assert.NoError(t, usedErr, "a change that was made is recorded even if the client went away")
	require.True(t, hasDeadline, "writing is bounded in time")
	assert.WithinDuration(t, time.Now().Add(5*time.Second), deadline, 2*time.Second)
}
