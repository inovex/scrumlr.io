package auditlog

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var baseTime = time.Date(2026, time.December, 4, 10, 0, 0, 123456000, time.UTC)

func targetRow(t TargetType, id string) (*TargetType, *string) {
	return &t, &id
}

func adminRow(actor uuid.UUID, action Action, at time.Time) DatabaseEntry {
	return DatabaseEntry{
		ID:         uuid.New(),
		OccurredAt: at,
		ActorType:  ActorTypeAdmin,
		ActorID:    &actor,
		Action:     action,
		Outcome:    OutcomeSuccess,
		Details:    json.RawMessage(`{}`),
	}
}

func withTarget(row DatabaseEntry, targetType TargetType, id string) DatabaseEntry {
	row.TargetType, row.TargetID = targetRow(targetType, id)
	return row
}

// sameIDs matches a lookup argument containing exactly the given ids in any order and without duplicates.
func sameIDs(expected ...uuid.UUID) any {
	return mock.MatchedBy(func(ids []uuid.UUID) bool {
		if len(ids) != len(expected) {
			return false
		}
		seen := map[uuid.UUID]bool{}
		for _, id := range ids {
			seen[id] = true
		}
		for _, id := range expected {
			if !seen[id] {
				return false
			}
		}
		return len(seen) == len(expected)
	})
}

// --- cursor ---

func TestCursor_RoundTripKeepsTimeAndId(t *testing.T) {
	position := Keyset{OccurredAt: baseTime, ID: uuid.New()}

	cursor := EncodeCursor(position)
	decoded, err := DecodeCursor(cursor)

	require.NoError(t, err)
	assert.True(t, position.OccurredAt.Equal(decoded.OccurredAt), "expected %s, got %s", position.OccurredAt, decoded.OccurredAt)
	assert.Equal(t, position.ID, decoded.ID)
}

func TestCursor_IsUrlSafe(t *testing.T) {
	cursor := EncodeCursor(Keyset{OccurredAt: baseTime, ID: uuid.New()})

	assert.NotEmpty(t, cursor)
	assert.Regexp(t, regexp.MustCompile(`^[A-Za-z0-9_-]+=*$`), cursor)
}

func TestCursor_EntriesAtTheSameTimeHaveDifferentCursors(t *testing.T) {
	first := EncodeCursor(Keyset{OccurredAt: baseTime, ID: uuid.New()})
	second := EncodeCursor(Keyset{OccurredAt: baseTime, ID: uuid.New()})

	assert.NotEqual(t, first, second)
}

func TestDecodeCursor_RejectsCursorsNotCreatedByTheServer(t *testing.T) {
	valid := EncodeCursor(Keyset{OccurredAt: baseTime, ID: uuid.New()})
	cursors := map[string]string{
		"empty":            "",
		"not base64":       "!!!not-a-cursor!!!",
		"base64 of text":   base64.RawURLEncoding.EncodeToString([]byte("hello")),
		"base64 of a uuid": base64.RawURLEncoding.EncodeToString([]byte(uuid.New().String())),
		"truncated":        valid[:len(valid)/2],
	}

	for name, cursor := range cursors {
		t.Run(name, func(t *testing.T) {
			_, err := DecodeCursor(cursor)

			assert.ErrorIs(t, err, ErrInvalidCursor)
		})
	}
}

// --- list ---

func TestServiceList_EmptyLogIsAnEmptyLastPage(t *testing.T) {
	// no name lookups are expected for an empty page
	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return([]DatabaseEntry{}, nil)

	page, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 50})

	require.NoError(t, err)
	assert.NotNil(t, page.Entries, "an empty page has an empty list, not null")
	assert.Empty(t, page.Entries)
	assert.Nil(t, page.NextCursor)
	assert.Equal(t, 365, page.RetentionDays)
}

func TestServiceList_ReportsTheConfiguredRetention(t *testing.T) {
	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return([]DatabaseEntry{}, nil)

	page, err := NewService(db, 90).List(t.Context(), ListQuery{Limit: 50})

	require.NoError(t, err)
	assert.Equal(t, 90, page.RetentionDays)
}

func TestDefaultRetentionDays_Is365(t *testing.T) {
	assert.Equal(t, 365, DefaultRetentionDays)
}

func TestServiceList_PassesFilterAndPositionAndAsksForOneMoreRow(t *testing.T) {
	actor := uuid.New()
	from := baseTime.Add(-time.Hour)
	to := baseTime
	denied := OutcomeDenied
	query := ListQuery{
		Filter: Filter{
			Actions: []Action{ActionAccessDenied, ActionSettingsUpdated},
			ActorID: &actor,
			Outcome: &denied,
			From:    &from,
			To:      &to,
		},
		After: &Keyset{OccurredAt: baseTime, ID: uuid.New()},
		Limit: 20,
	}
	db := NewMockDatabase(t)
	var got ListQuery
	db.EXPECT().List(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, q ListQuery) ([]DatabaseEntry, error) {
			got = q
			return []DatabaseEntry{}, nil
		}).Once()

	_, err := NewService(db, 365).List(t.Context(), query)

	require.NoError(t, err)
	assert.Equal(t, query.Filter, got.Filter)
	assert.Equal(t, query.After, got.After)
	assert.Equal(t, 21, got.Limit, "one more row than requested tells whether there is a next page")
}

func TestServiceList_MoreRowsThanTheLimitGiveANextCursorAtTheLastReturnedEntry(t *testing.T) {
	actor := uuid.New()
	// three entries at the same time: the cursor must contain the id to continue between them
	rows := []DatabaseEntry{
		adminRow(actor, ActionAdminGranted, baseTime),
		adminRow(actor, ActionAdminGranted, baseTime),
		adminRow(actor, ActionAdminGranted, baseTime),
	}
	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return(rows, nil)
	db.EXPECT().UserNames(mock.Anything, mock.Anything).Return(map[uuid.UUID]string{actor: "Ada"}, nil)

	page, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 2})

	require.NoError(t, err)
	require.Len(t, page.Entries, 2)
	assert.Equal(t, rows[0].ID, page.Entries[0].ID)
	assert.Equal(t, rows[1].ID, page.Entries[1].ID)
	require.NotNil(t, page.NextCursor)
	position, err := DecodeCursor(*page.NextCursor)
	require.NoError(t, err)
	assert.Equal(t, rows[1].ID, position.ID)
	assert.True(t, rows[1].OccurredAt.Equal(position.OccurredAt))
}

func TestServiceList_ExactlyLimitRowsIsTheLastPage(t *testing.T) {
	actor := uuid.New()
	rows := []DatabaseEntry{adminRow(actor, ActionAdminGranted, baseTime), adminRow(actor, ActionAdminRevoked, baseTime.Add(-time.Second))}
	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return(rows, nil)
	db.EXPECT().UserNames(mock.Anything, mock.Anything).Return(map[uuid.UUID]string{actor: "Ada"}, nil)

	page, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 2})

	require.NoError(t, err)
	assert.Len(t, page.Entries, 2)
	assert.Nil(t, page.NextCursor)
}

func TestServiceList_MapsTheStoredFields(t *testing.T) {
	actor := uuid.New()
	target := uuid.New()
	row := withTarget(adminRow(actor, ActionAdminGranted, baseTime), TargetTypeUser, target.String())
	row.ReasonCode = new(ReasonOther)
	row.TicketRef = new("DSR-1")
	row.Details = json.RawMessage(`{"columnCount":3}`)
	denied := adminRow(actor, ActionAccessDenied, baseTime.Add(-time.Minute))
	denied.Outcome = OutcomeDenied
	denied.Details = json.RawMessage(`{"method":"GET","route":"/admin/settings"}`)
	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return([]DatabaseEntry{row, denied}, nil)
	db.EXPECT().UserNames(mock.Anything, mock.Anything).Return(map[uuid.UUID]string{}, nil)

	page, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 50})

	require.NoError(t, err)
	require.Len(t, page.Entries, 2)
	first := page.Entries[0]
	assert.Equal(t, row.ID, first.ID)
	assert.True(t, baseTime.Equal(first.OccurredAt))
	assert.Equal(t, ActionAdminGranted, first.Action)
	assert.Equal(t, OutcomeSuccess, first.Outcome)
	assert.Equal(t, new(ReasonOther), first.ReasonCode)
	assert.Equal(t, new("DSR-1"), first.TicketRef)
	assert.JSONEq(t, `{"columnCount":3}`, string(first.Details))
	assert.Nil(t, first.Receipt, "the receipt is only part of a single entry")

	second := page.Entries[1]
	assert.Equal(t, OutcomeDenied, second.Outcome)
	assert.Nil(t, second.Target)
	assert.JSONEq(t, `{"method":"GET","route":"/admin/settings"}`, string(second.Details))
}

func TestServiceList_ResolvesLabelsWhenTheLogIsRead(t *testing.T) {
	ada := uuid.New()
	deletedAdmin := uuid.New()
	user := uuid.New()
	deletedUser := uuid.New()
	board := uuid.New()
	unnamedOrDeletedBoard := uuid.New()
	template := uuid.New()
	provider := uuid.New()
	deletedProvider := uuid.New()

	cli := DatabaseEntry{ID: uuid.New(), OccurredAt: baseTime, ActorType: ActorTypeCLI, Action: ActionAdminGranted, Outcome: OutcomeSuccess, Details: json.RawMessage(`{}`)}
	cli = withTarget(cli, TargetTypeUser, user.String())
	deletion := withTarget(adminRow(ada, ActionUserDeleted, baseTime), TargetTypeUser, deletedUser.String())
	deletion.ActorLabel = new("Ada at that time")

	rows := []DatabaseEntry{
		withTarget(adminRow(ada, ActionAdminGranted, baseTime), TargetTypeUser, user.String()),
		withTarget(adminRow(deletedAdmin, ActionAdminRevoked, baseTime), TargetTypeUser, deletedUser.String()),
		cli,
		deletion,
		withTarget(adminRow(ada, ActionBoardDeleted, baseTime), TargetTypeBoard, board.String()),
		withTarget(adminRow(ada, ActionBoardDeleted, baseTime), TargetTypeBoard, unnamedOrDeletedBoard.String()),
		withTarget(adminRow(ada, ActionTemplateUpdated, baseTime), TargetTypeTemplate, template.String()),
		withTarget(adminRow(ada, ActionProviderEnabled, baseTime), TargetTypeProvider, provider.String()),
		withTarget(adminRow(ada, ActionProviderDeleted, baseTime), TargetTypeProvider, deletedProvider.String()),
		withTarget(adminRow(ada, ActionProviderDisabled, baseTime), TargetTypeProvider, "google"),
		withTarget(adminRow(ada, ActionSettingsUpdated, baseTime), TargetTypeSetting, "anonymousJoinEnabled"),
	}

	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return(rows, nil)
	// one lookup per kind and page, with every id once: no lookup per entry
	db.EXPECT().UserNames(mock.Anything, sameIDs(ada, deletedAdmin, user, deletedUser)).
		Return(map[uuid.UUID]string{ada: "Ada", user: "Bob"}, nil).Once()
	db.EXPECT().BoardNames(mock.Anything, sameIDs(board, unnamedOrDeletedBoard)).
		Return(map[uuid.UUID]string{board: "Retro 42"}, nil).Once()
	db.EXPECT().TemplateNames(mock.Anything, sameIDs(template)).
		Return(map[uuid.UUID]string{template: "Lean coffee"}, nil).Once()
	db.EXPECT().ProviderNames(mock.Anything, sameIDs(provider, deletedProvider)).
		Return(map[uuid.UUID]string{provider: "Company SSO"}, nil).Once()

	page, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 50})

	require.NoError(t, err)
	require.Len(t, page.Entries, len(rows))
	e := page.Entries

	assert.Equal(t, new("Ada"), e[0].Actor.Label, "admin name at read time")
	assert.Equal(t, new("Bob"), e[0].Target.Label, "user name at read time")
	assert.Equal(t, TargetTypeUser, e[0].Target.Type)
	assert.Equal(t, user.String(), e[0].Target.ID)

	assert.Nil(t, e[1].Actor.Label, "deleted admin")
	require.NotNil(t, e[1].Actor.ID)
	assert.Equal(t, deletedAdmin, *e[1].Actor.ID, "the id of a deleted actor is kept")
	assert.Nil(t, e[1].Target.Label, "deleted user")

	assert.Equal(t, ActorTypeCLI, e[2].Actor.Type)
	assert.Nil(t, e[2].Actor.ID)
	assert.Equal(t, new(CLIActorLabel), e[2].Actor.Label)

	assert.Equal(t, new("Ada at that time"), e[3].Actor.Label, "the stored label of a deletion wins over the current name")
	assert.Nil(t, e[3].Target.Label)

	assert.Equal(t, new("Retro 42"), e[4].Target.Label)
	assert.Nil(t, e[5].Target.Label, "deleted or unnamed board")
	assert.Equal(t, new("Lean coffee"), e[6].Target.Label)
	assert.Equal(t, new("Company SSO"), e[7].Target.Label)
	assert.Nil(t, e[8].Target.Label, "deleted provider")
	assert.Equal(t, new("google"), e[9].Target.Label, "providers of the deployment are named by their slug")
	assert.Equal(t, new("anonymousJoinEnabled"), e[10].Target.Label, "settings are named by their key")
}

func TestServiceList_OnlyLooksUpKindsThatOccurOnThePage(t *testing.T) {
	ada := uuid.New()
	rows := []DatabaseEntry{withTarget(adminRow(ada, ActionSettingsUpdated, baseTime), TargetTypeSetting, "anonymousJoinEnabled")}
	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return(rows, nil)
	db.EXPECT().UserNames(mock.Anything, sameIDs(ada)).Return(map[uuid.UUID]string{ada: "Ada"}, nil).Once()

	page, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 50})

	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
}

func TestServiceList_ReturnsListErrors(t *testing.T) {
	db := NewMockDatabase(t)
	dbErr := errors.New("connection lost")
	db.EXPECT().List(mock.Anything, mock.Anything).Return(nil, dbErr)

	_, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 50})

	assert.ErrorIs(t, err, dbErr)
}

func TestServiceList_ReturnsLookupErrors(t *testing.T) {
	ada := uuid.New()
	db := NewMockDatabase(t)
	dbErr := errors.New("connection lost")
	db.EXPECT().List(mock.Anything, mock.Anything).Return([]DatabaseEntry{adminRow(ada, ActionAdminGranted, baseTime)}, nil)
	db.EXPECT().UserNames(mock.Anything, mock.Anything).Return(nil, dbErr)

	_, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 50})

	assert.ErrorIs(t, err, dbErr)
}

// --- get ---

func TestServiceGet_ReturnsTheEntryWithLabels(t *testing.T) {
	ada := uuid.New()
	user := uuid.New()
	row := withTarget(adminRow(ada, ActionAdminGranted, baseTime), TargetTypeUser, user.String())
	db := NewMockDatabase(t)
	db.EXPECT().Get(mock.Anything, row.ID).Return(row, nil)
	db.EXPECT().UserNames(mock.Anything, sameIDs(ada, user)).Return(map[uuid.UUID]string{ada: "Ada"}, nil).Once()

	entry, err := NewService(db, 365).Get(t.Context(), row.ID)

	require.NoError(t, err)
	assert.Equal(t, row.ID, entry.ID)
	assert.Equal(t, new("Ada"), entry.Actor.Label)
	require.NotNil(t, entry.Target)
	assert.Nil(t, entry.Target.Label)
	assert.Nil(t, entry.Receipt, "only deletions carry a receipt")
}

func TestServiceGet_UnknownEntryIsNotFound(t *testing.T) {
	id := uuid.New()
	db := NewMockDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseEntry{}, sql.ErrNoRows)

	_, err := NewService(db, 365).Get(t.Context(), id)

	assert.ErrorIs(t, err, ErrNotFound)
}

func TestServiceGet_ReturnsOtherStorageErrors(t *testing.T) {
	id := uuid.New()
	db := NewMockDatabase(t)
	dbErr := errors.New("connection lost")
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseEntry{}, dbErr)

	_, err := NewService(db, 365).Get(t.Context(), id)

	assert.ErrorIs(t, err, dbErr)
	assert.NotErrorIs(t, err, ErrNotFound)
}

func TestServiceGet_DeletionEntriesCarryTheStoredReceiptWithTheAuditId(t *testing.T) {
	for _, action := range []Action{ActionUserDeleted, ActionBoardDeleted} {
		t.Run(string(action), func(t *testing.T) {
			ada := uuid.New()
			target := uuid.New()
			targetType := TargetTypeUser
			if action == ActionBoardDeleted {
				targetType = TargetTypeBoard
			}
			row := withTarget(adminRow(ada, action, baseTime), targetType, target.String())
			row.ActorLabel = new("Ada")
			row.ReasonCode = new(ReasonDataSubjectRequest)
			row.Details = json.RawMessage(`{"receipt":{"deletedAt":"2026-12-04T10:00:00Z","actorLabel":"Ada","reasonCode":"DATA_SUBJECT_REQUEST","ticketRef":null},"causedByUser":null}`)
			db := NewMockDatabase(t)
			db.EXPECT().Get(mock.Anything, row.ID).Return(row, nil)
			db.EXPECT().UserNames(mock.Anything, mock.Anything).Return(map[uuid.UUID]string{}, nil).Maybe()
			db.EXPECT().BoardNames(mock.Anything, mock.Anything).Return(map[uuid.UUID]string{}, nil).Maybe()

			entry, err := NewService(db, 365).Get(t.Context(), row.ID)

			require.NoError(t, err)
			require.NotNil(t, entry.Receipt)
			var receipt map[string]any
			require.NoError(t, json.Unmarshal(entry.Receipt, &receipt))
			assert.Equal(t, row.ID.String(), receipt["auditId"])
			assert.Equal(t, "Ada", receipt["actorLabel"])
			assert.Equal(t, "DATA_SUBJECT_REQUEST", receipt["reasonCode"])
			assert.Equal(t, "2026-12-04T10:00:00Z", receipt["deletedAt"])
		})
	}
}

func TestServiceList_ResolvesTheNameOfADeniedUser(t *testing.T) {
	user := uuid.New()
	row := DatabaseEntry{ID: uuid.New(), OccurredAt: baseTime, ActorType: ActorTypeUser, ActorID: &user, Action: ActionAccessDenied,
		Outcome: OutcomeDenied, Details: json.RawMessage(`{"method":"GET","route":"/admin/settings"}`)}
	db := NewMockDatabase(t)
	db.EXPECT().List(mock.Anything, mock.Anything).Return([]DatabaseEntry{row}, nil)
	db.EXPECT().UserNames(mock.Anything, sameIDs(user)).Return(map[uuid.UUID]string{user: "Eve"}, nil).Once()

	page, err := NewService(db, 365).List(t.Context(), ListQuery{Limit: 50})

	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	assert.Equal(t, ActorTypeUser, page.Entries[0].Actor.Type)
	assert.Equal(t, new("Eve"), page.Entries[0].Actor.Label)
}
