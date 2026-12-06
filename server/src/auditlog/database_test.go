package auditlog

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"
	"scrumlr.io/server/initialize/testDbTemplates"
)

// DatabaseAuditLogTestSuite runs against a migrated Postgres database (testcontainers).
type DatabaseAuditLogTestSuite struct {
	suite.Suite
	db *bun.DB

	user        uuid.UUID
	board       uuid.UUID
	unnamed     uuid.UUID
	template    uuid.UUID
	provider    uuid.UUID
	missingUser uuid.UUID
}

func TestDatabaseAuditLogTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseAuditLogTestSuite))
}

func (s *DatabaseAuditLogTestSuite) SetupTest() {
	// fixed ids: the seeded template database is cached by the seed name
	s.user = uuid.MustParse("a0d17000-0000-4000-8000-000000000001")
	s.board = uuid.MustParse("a0d17000-0000-4000-8000-000000000002")
	s.unnamed = uuid.MustParse("a0d17000-0000-4000-8000-000000000003")
	s.template = uuid.MustParse("a0d17000-0000-4000-8000-000000000004")
	s.provider = uuid.MustParse("a0d17000-0000-4000-8000-000000000005")
	s.missingUser = uuid.MustParse("a0d17000-0000-4000-8000-000000000006")
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "audit_log_database_test_data",
		Func: s.seed,
	})
}

func (s *DatabaseAuditLogTestSuite) seed(db *bun.DB) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		_, err := db.ExecContext(ctx, query, args...)
		if err != nil {
			panic(err)
		}
	}
	exec(`insert into users (id, name, account_type) values (?, 'Ada', 'GOOGLE')`, s.user)
	exec(`insert into boards (id, name) values (?, 'Retro 42')`, s.board)
	exec(`insert into boards (id) values (?)`, s.unnamed)
	exec(`insert into board_templates (id, name, creator) values (?, 'Lean coffee', null)`, s.template)
	exec(`insert into auth_providers (id, slug, display_name, discovery_url, client_id, client_secret_enc) values (?, 'company-sso', 'Company SSO', 'https://sso.example.com', 'scrumlr', '\x00')`, s.provider)
}

func (s *DatabaseAuditLogTestSuite) row(action Action, at time.Time) DatabaseEntry {
	actor := s.user
	return DatabaseEntry{
		OccurredAt: at,
		ActorType:  ActorTypeAdmin,
		ActorID:    &actor,
		Action:     action,
		Outcome:    OutcomeSuccess,
		Details:    json.RawMessage(`{}`),
	}
}

func (s *DatabaseAuditLogTestSuite) Test_Database_InsertReturnsIdAndTime() {
	t := s.T()
	database := NewDatabase(s.db)
	row := s.row(ActionSettingsUpdated, time.Time{})
	row.TargetType, row.TargetID = targetRow(TargetTypeSetting, "anonymousJoinEnabled")
	row.Details = json.RawMessage(`{"key":"anonymousJoinEnabled","oldValue":true,"newValue":false}`)

	stored, err := database.Insert(context.Background(), row)

	require.NoError(t, err)
	assert.NotEqual(t, uuid.UUID{}, stored.ID)
	assert.False(t, stored.OccurredAt.IsZero())
	read, err := database.Get(context.Background(), stored.ID)
	require.NoError(t, err)
	assert.JSONEq(t, string(row.Details), string(read.Details))
	assert.Equal(t, "anonymousJoinEnabled", *read.TargetID)
}

func (s *DatabaseAuditLogTestSuite) Test_Database_InsertTxIsRolledBackWithTheTransaction() {
	t := s.T()
	database := NewDatabase(s.db)
	tx, err := s.db.BeginTx(context.Background(), nil)
	require.NoError(t, err)

	stored, err := database.InsertTx(context.Background(), tx, s.row(ActionAdminGranted, time.Now()))
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())

	_, err = database.Get(context.Background(), stored.ID)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func (s *DatabaseAuditLogTestSuite) Test_Database_ConstraintsRejectInvalidRows() {
	t := s.T()
	tests := map[string]string{
		"unknown actor type":         `insert into admin_audit_log (actor_type, action) values ('ROBOT', 'admin.granted')`,
		"action without dot":         `insert into admin_audit_log (actor_type, action) values ('ADMIN', 'granted')`,
		"target type without id":     `insert into admin_audit_log (actor_type, action, target_type) values ('ADMIN', 'admin.granted', 'USER')`,
		"target id without type":     `insert into admin_audit_log (actor_type, action, target_id) values ('ADMIN', 'admin.granted', 'x')`,
		"unknown target type":        `insert into admin_audit_log (actor_type, action, target_type, target_id) values ('ADMIN', 'admin.granted', 'NOTE', 'x')`,
		"unknown outcome":            `insert into admin_audit_log (actor_type, action, outcome) values ('ADMIN', 'admin.granted', 'FAILED')`,
		"unknown reason code":        `insert into admin_audit_log (actor_type, action, reason_code) values ('ADMIN', 'user.deleted', 'BECAUSE')`,
		"details that are a list":    `insert into admin_audit_log (actor_type, action, details) values ('ADMIN', 'admin.granted', '[]')`,
		"ticket longer than 64":      `insert into admin_audit_log (actor_type, action, ticket_ref) values ('ADMIN', 'user.deleted', repeat('t', 65))`,
		"actor label longer than 64": `insert into admin_audit_log (actor_type, action, actor_label) values ('ADMIN', 'user.deleted', repeat('a', 65))`,
	}
	for name, query := range tests {
		_, err := s.db.ExecContext(context.Background(), query)
		assert.Error(t, err, name)
	}

	_, err := s.db.ExecContext(context.Background(), `insert into admin_audit_log (actor_type, action) values ('CLI', 'admin.granted')`)
	assert.NoError(t, err, "defaults: occurred_at now, outcome SUCCESS, details {}")
}

func (s *DatabaseAuditLogTestSuite) Test_Database_StoresTheEntriesOfTheEncryptionCommandLine() {
	t := s.T()
	writer := NewWriter(NewDatabase(s.db))
	entries := []Entry{
		EncryptionMigrationStarted(EncryptionDirectionEncrypt, 2, 100),
		EncryptionMigrationFinished(EncryptionMigrationFinishedDetails{Direction: EncryptionDirectionEncrypt, Completed: true, Notes: 7}),
		EncryptionLocked("notes_text_must_be_encrypted"),
		EncryptionUnlocked("notes_text_must_be_encrypted"),
		EncryptionRewrapped(EncryptionRewrappedDetails{ActiveVersion: 2, Completed: true, Rewrapped: 3}),
	}

	for _, entry := range entries {
		id, err := writer.Write(context.Background(), entry)
		require.NoError(t, err, entry.Action)

		read, err := NewDatabase(s.db).Get(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, entry.Action, read.Action)
		assert.Equal(t, ActorTypeCLI, read.ActorType)
		assert.Nil(t, read.TargetType)
	}
}

func (s *DatabaseAuditLogTestSuite) Test_Database_StoresDeniedAccessOfAUserWithoutAdminRole() {
	t := s.T()
	database := NewDatabase(s.db)
	row := s.row(ActionAccessDenied, time.Now())
	row.ActorType = ActorTypeUser
	row.Outcome = OutcomeDenied
	row.Details = json.RawMessage(`{"method":"GET","route":"/admin/settings"}`)

	stored, err := database.Insert(context.Background(), row)

	require.NoError(t, err)
	read, err := database.Get(context.Background(), stored.ID)
	require.NoError(t, err)
	assert.Equal(t, ActorTypeUser, read.ActorType)
	assert.Equal(t, OutcomeDenied, read.Outcome)
}

func (s *DatabaseAuditLogTestSuite) Test_Database_MigrationCreatesTheIndexesOfTheLogAndTheUserData() {
	t := s.T()
	var names []string
	err := s.db.NewRaw(`select indexname from pg_indexes where schemaname = current_schema()`).Scan(context.Background(), &names)
	require.NoError(t, err)

	for _, index := range []string{
		"admin_audit_log_occurred_at_id_idx",
		"admin_audit_log_action_occurred_at_idx",
		"admin_audit_log_actor_id_occurred_at_idx",
		"admin_audit_log_target_id_action_idx",
		"notes_author_idx",
		"votes_user_idx",
		"reactions_user_idx",
		"board_templates_creator_idx",
		"users_lower_name_idx",
		"oidc_users_id_idx",
		"board_sessions_owner_board_idx",
	} {
		assert.Contains(t, names, index)
	}
}

func (s *DatabaseAuditLogTestSuite) Test_Database_ListPagesThroughEntriesAtTheSameTime() {
	t := s.T()
	database := NewDatabase(s.db)
	at := time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC)
	ids := map[uuid.UUID]bool{}
	for i := 0; i < 5; i++ {
		stored, err := database.Insert(context.Background(), s.row(ActionAdminGranted, at))
		require.NoError(t, err)
		ids[stored.ID] = true
	}
	older, err := database.Insert(context.Background(), s.row(ActionAdminRevoked, at.Add(-time.Hour)))
	require.NoError(t, err)

	var seen []DatabaseEntry
	var after *Keyset
	for page := 0; page < 10; page++ {
		rows, err := database.List(context.Background(), ListQuery{After: after, Limit: 2})
		require.NoError(t, err)
		if len(rows) == 0 {
			break
		}
		seen = append(seen, rows...)
		last := rows[len(rows)-1]
		after = &Keyset{OccurredAt: last.OccurredAt, ID: last.ID}
	}

	require.Len(t, seen, 6, "every entry exactly once")
	for i := 1; i < len(seen); i++ {
		prev, cur := seen[i-1], seen[i]
		ordered := prev.OccurredAt.After(cur.OccurredAt) ||
			(prev.OccurredAt.Equal(cur.OccurredAt) && prev.ID.String() > cur.ID.String())
		assert.True(t, ordered, "occurred_at DESC, id DESC")
	}
	assert.Equal(t, older.ID, seen[5].ID)
}

func (s *DatabaseAuditLogTestSuite) Test_Database_ListFilters() {
	t := s.T()
	database := NewDatabase(s.db)
	at := time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC)
	granted, err := database.Insert(context.Background(), s.row(ActionAdminGranted, at))
	require.NoError(t, err)
	denied := s.row(ActionAccessDenied, at.Add(time.Hour))
	denied.Outcome = OutcomeDenied
	denied.ActorID = &s.missingUser
	deniedRow, err := database.Insert(context.Background(), denied)
	require.NoError(t, err)
	setting := s.row(ActionSettingsUpdated, at.Add(2*time.Hour))
	setting.TargetType, setting.TargetID = targetRow(TargetTypeSetting, "anonymousJoinEnabled")
	settingRow, err := database.Insert(context.Background(), setting)
	require.NoError(t, err)

	idsOf := func(filter Filter) []uuid.UUID {
		rows, err := database.List(context.Background(), ListQuery{Filter: filter, Limit: 50})
		require.NoError(t, err)
		result := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			result = append(result, r.ID)
		}
		return result
	}
	deniedOutcome := OutcomeDenied
	from := at.Add(time.Hour)
	to := at.Add(2 * time.Hour)

	assert.ElementsMatch(t, []uuid.UUID{granted.ID, settingRow.ID}, idsOf(Filter{Actions: []Action{ActionAdminGranted, ActionSettingsUpdated}}))
	assert.ElementsMatch(t, []uuid.UUID{deniedRow.ID}, idsOf(Filter{ActorID: &s.missingUser}))
	assert.ElementsMatch(t, []uuid.UUID{settingRow.ID}, idsOf(Filter{TargetID: new("anonymousJoinEnabled")}))
	assert.ElementsMatch(t, []uuid.UUID{deniedRow.ID}, idsOf(Filter{Outcome: &deniedOutcome}))
	assert.ElementsMatch(t, []uuid.UUID{deniedRow.ID}, idsOf(Filter{From: &from, To: &to}), "from is inclusive, to is exclusive")
}

func (s *DatabaseAuditLogTestSuite) Test_Database_GetUnknownEntryIsNoRows() {
	_, err := NewDatabase(s.db).Get(context.Background(), uuid.New())

	assert.ErrorIs(s.T(), err, sql.ErrNoRows)
}

func (s *DatabaseAuditLogTestSuite) Test_Database_NameLookupsOnlyReturnExistingObjects() {
	t := s.T()
	database := NewDatabase(s.db)
	ctx := context.Background()

	users, err := database.UserNames(ctx, []uuid.UUID{s.user, s.missingUser})
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]string{s.user: "Ada"}, users)

	boards, err := database.BoardNames(ctx, []uuid.UUID{s.board, s.unnamed, uuid.New()})
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]string{s.board: "Retro 42"}, boards)

	templates, err := database.TemplateNames(ctx, []uuid.UUID{s.template, uuid.New()})
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]string{s.template: "Lean coffee"}, templates)

	providers, err := database.ProviderNames(ctx, []uuid.UUID{s.provider, uuid.New()})
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]string{s.provider: "Company SSO"}, providers)
}
