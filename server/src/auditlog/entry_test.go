package auditlog

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAllActions_AreExactlyTheContractActions(t *testing.T) {
	expected := []Action{
		"settings.updated",
		"provider.created", "provider.deleted", "provider.enabled", "provider.disabled",
		"template.created", "template.updated", "template.deleted",
		"admin.granted", "admin.revoked",
		"user.searched", "user.exported", "user.deleted",
		"board.deleted", "board.owner_transferred",
		"access.denied",
		"encryption.mode_changed",
		"encryption.migration_started", "encryption.migration_finished",
		"encryption.locked", "encryption.unlocked",
		"encryption.rewrapped",
	}

	assert.ElementsMatch(t, expected, AllActions())
}

// actionPattern must match the database constraint admin_audit_log_action_check, which rejects other actions.
var actionPattern = regexp.MustCompile(`^[a-z_]+\.[a-z_]+$`)

func TestAllActions_MatchTheActionConstraintOfTheDatabase(t *testing.T) {
	for _, action := range AllActions() {
		t.Run(string(action), func(t *testing.T) {
			assert.Regexp(t, actionPattern, string(action))
		})
	}
}

func TestParseAction_AcceptsEveryKnownAction(t *testing.T) {
	actions := AllActions()
	require.NotEmpty(t, actions)

	for _, action := range actions {
		t.Run(string(action), func(t *testing.T) {
			parsed, err := ParseAction(string(action))

			require.NoError(t, err)
			assert.Equal(t, action, parsed)
		})
	}
}

func TestParseAction_RejectsUnknownActions(t *testing.T) {
	names := map[string]string{
		"reserved, but not built": "user.anonymized",
		"empty":                   "",
		"upper case":              "SETTINGS.UPDATED",
		"surrounding space":       " settings.updated",
		"only the prefix":         "settings",
		"made up":                 "notes.read",
	}

	for name, value := range names {
		t.Run(name, func(t *testing.T) {
			_, err := ParseAction(value)

			assert.ErrorIs(t, err, ErrUnknownAction)
		})
	}
}

func TestActors_AdminHasIdAndCommandLineHasNone(t *testing.T) {
	id := uuid.New()

	admin := AdminActor(id)
	cli := CLIActor()

	assert.Equal(t, ActorTypeAdmin, admin.Type)
	require.NotNil(t, admin.ID)
	assert.Equal(t, id, *admin.ID)
	assert.Nil(t, admin.Label, "admin names are resolved when the log is read, not stored")

	assert.Equal(t, ActorTypeCLI, cli.Type)
	assert.Nil(t, cli.ID, "changes made with the command line have no actor id")
	assert.Nil(t, cli.Label)
}

func TestEntryConstructors_BuildValidEntriesForTheirAction(t *testing.T) {
	actor := uuid.New()
	target := uuid.New()

	tests := []struct {
		name           string
		entry          Entry
		action         Action
		actorType      ActorType
		actorID        *uuid.UUID
		target         *Target
		outcome        Outcome
		expectedDetail Details
	}{
		{
			name:   "settings updated",
			entry:  SettingsUpdated(actor, "anonymousJoinEnabled", json.RawMessage(`true`), json.RawMessage(`false`)),
			action: ActionSettingsUpdated, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeSetting, ID: "anonymousJoinEnabled"},
			expectedDetail: SettingsUpdatedDetails{Key: "anonymousJoinEnabled", OldValue: json.RawMessage(`true`), NewValue: json.RawMessage(`false`)},
		},
		{
			name:   "provider created",
			entry:  ProviderCreated(actor, target, "company-sso", "OIDC"),
			action: ActionProviderCreated, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeProvider, ID: target.String()},
			expectedDetail: ProviderDetails{Slug: "company-sso", Type: "OIDC"},
		},
		{
			name:   "provider deleted",
			entry:  ProviderDeleted(actor, target, "company-sso", "OIDC"),
			action: ActionProviderDeleted, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeProvider, ID: target.String()},
			expectedDetail: ProviderDetails{Slug: "company-sso", Type: "OIDC"},
		},
		{
			name:   "custom provider enabled",
			entry:  ProviderEnabled(actor, target.String(), "company-sso"),
			action: ActionProviderEnabled, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeProvider, ID: target.String()},
			expectedDetail: ProviderToggleDetails{Slug: "company-sso"},
		},
		{
			name:   "deployment provider disabled by slug",
			entry:  ProviderDisabled(actor, "google", "google"),
			action: ActionProviderDisabled, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeProvider, ID: "google"},
			expectedDetail: ProviderToggleDetails{Slug: "google"},
		},
		{
			name:   "template created",
			entry:  TemplateCreated(actor, target, 3),
			action: ActionTemplateCreated, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeTemplate, ID: target.String()},
			expectedDetail: TemplateDetails{ColumnCount: 3},
		},
		{
			name:   "template updated",
			entry:  TemplateUpdated(actor, target, 4),
			action: ActionTemplateUpdated, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeTemplate, ID: target.String()},
			expectedDetail: TemplateDetails{ColumnCount: 4},
		},
		{
			name:   "template deleted",
			entry:  TemplateDeleted(actor, target, 2),
			action: ActionTemplateDeleted, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeTemplate, ID: target.String()},
			expectedDetail: TemplateDetails{ColumnCount: 2},
		},
		{
			name:   "admin granted by an admin",
			entry:  AdminGranted(AdminActor(actor), target),
			action: ActionAdminGranted, actorType: ActorTypeAdmin, actorID: &actor,
			target:         &Target{Type: TargetTypeUser, ID: target.String()},
			expectedDetail: NoDetails{},
		},
		{
			name:   "admin revoked with the command line",
			entry:  AdminRevoked(CLIActor(), target),
			action: ActionAdminRevoked, actorType: ActorTypeCLI, actorID: nil,
			target:         &Target{Type: TargetTypeUser, ID: target.String()},
			expectedDetail: NoDetails{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.action, tt.entry.Action)
			assert.Equal(t, tt.actorType, tt.entry.Actor.Type)
			assert.Equal(t, tt.actorID, tt.entry.Actor.ID)
			assert.Equal(t, tt.target, tt.entry.Target)
			assert.Contains(t, []Outcome{"", OutcomeSuccess}, tt.entry.Outcome, "changes are successful")
			assert.Equal(t, tt.expectedDetail, tt.entry.Details)
			assert.Nil(t, tt.entry.ReasonCode)
			assert.Nil(t, tt.entry.TicketRef)
			assert.NoError(t, tt.entry.Validate())
		})
	}
}

func TestAccessDenied_IsADeniedEntryWithoutTarget(t *testing.T) {
	user := uuid.New()

	entry := AccessDenied(user, "GET", "/admin/users/{id}")

	assert.Equal(t, ActionAccessDenied, entry.Action)
	assert.Equal(t, OutcomeDenied, entry.Outcome)
	require.NotNil(t, entry.Actor.ID)
	assert.Equal(t, user, *entry.Actor.ID)
	assert.Nil(t, entry.Target)
	assert.Equal(t, AccessDeniedDetails{Method: "GET", Route: "/admin/users/{id}"}, entry.Details)
	assert.NoError(t, entry.Validate())
}

func validEntry() Entry {
	actor := uuid.New()
	return Entry{
		Action:  ActionAdminGranted,
		Actor:   Actor{Type: ActorTypeAdmin, ID: &actor},
		Target:  &Target{Type: TargetTypeUser, ID: uuid.New().String()},
		Details: NoDetails{},
	}
}

func TestEntryValidate_AcceptsAValidEntryWithDefaultOutcome(t *testing.T) {
	assert.NoError(t, validEntry().Validate())
}

func TestEntryValidate_AcceptsKnownReasonCodesAndShortTicketReferences(t *testing.T) {
	// reason codes and ticket references belong to deletions; ABANDONED only to boards
	for _, reason := range []string{ReasonDataSubjectRequest, ReasonAbuse, ReasonOther, ReasonAbandoned} {
		t.Run(reason, func(t *testing.T) {
			entry := validBoardDeletion()
			entry.ReasonCode = new(reason)
			entry.TicketRef = new(strings.Repeat("x", 64))

			assert.NoError(t, entry.Validate())
		})
	}
}

func TestEntryValidate_RejectsEntriesBreakingTheRules(t *testing.T) {
	someone := uuid.New()

	tests := []struct {
		name   string
		change func(e *Entry)
	}{
		{name: "unknown action", change: func(e *Entry) { e.Action = "notes.read" }},
		{name: "reserved action", change: func(e *Entry) { e.Action = "user.anonymized" }},
		{name: "missing details", change: func(e *Entry) { e.Details = nil }},
		{name: "details of another action", change: func(e *Entry) { e.Details = ProviderDetails{Slug: "x", Type: "OIDC"} }},
		{name: "settings details for a provider change", change: func(e *Entry) {
			e.Action = ActionProviderCreated
			e.Target = &Target{Type: TargetTypeProvider, ID: uuid.New().String()}
			e.Details = SettingsUpdatedDetails{Key: "clientSecret", NewValue: json.RawMessage(`"secret"`)}
		}},
		{name: "empty details for a provider change", change: func(e *Entry) {
			e.Action = ActionProviderCreated
			e.Target = &Target{Type: TargetTypeProvider, ID: uuid.New().String()}
			e.Details = NoDetails{}
		}},
		{name: "admin without id", change: func(e *Entry) { e.Actor = Actor{Type: ActorTypeAdmin} }},
		{name: "command line with id", change: func(e *Entry) { e.Actor = Actor{Type: ActorTypeCLI, ID: &someone} }},
		{name: "unknown actor type", change: func(e *Entry) { e.Actor = Actor{Type: "ROBOT", ID: &someone} }},
		{name: "actor label longer than 64 characters", change: func(e *Entry) { e.Actor.Label = new(strings.Repeat("a", 65)) }},
		{name: "target without id", change: func(e *Entry) { e.Target = &Target{Type: TargetTypeUser} }},
		{name: "unknown target type", change: func(e *Entry) { e.Target = &Target{Type: "NOTE", ID: uuid.New().String()} }},
		{name: "target id longer than 64 characters", change: func(e *Entry) {
			e.Target = &Target{Type: TargetTypeSetting, ID: strings.Repeat("k", 65)}
		}},
		{name: "unknown outcome", change: func(e *Entry) { e.Outcome = "FAILED" }},
		{name: "unknown reason code", change: func(e *Entry) { e.ReasonCode = new("BECAUSE") }},
		{name: "ticket reference longer than 64 characters", change: func(e *Entry) { e.TicketRef = new(strings.Repeat("t", 65)) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := validEntry()
			tt.change(&entry)

			assert.ErrorIs(t, entry.Validate(), ErrInvalidEntry)
		})
	}
}

func TestAccessDenied_ActorIsTheSignedInUserWithoutAdminRole(t *testing.T) {
	user := uuid.New()

	entry := AccessDenied(user, "GET", "/admin/settings")

	assert.Equal(t, ActorTypeUser, entry.Actor.Type, "the denied caller is no admin")
	assert.Nil(t, entry.Actor.Label)
}

func TestEntryValidate_UserActorIsOnlyAllowedForDeniedAccess(t *testing.T) {
	user := uuid.New()

	granted := validEntry()
	granted.Actor = Actor{Type: ActorTypeUser, ID: &user}
	withoutID := AccessDenied(user, "GET", "/admin/settings")
	withoutID.Actor.ID = nil

	assert.ErrorIs(t, granted.Validate(), ErrInvalidEntry, "users without admin role change nothing")
	assert.ErrorIs(t, withoutID.Validate(), ErrInvalidEntry, "a denied user is always known")
	assert.NoError(t, AccessDenied(user, "GET", "/admin/settings").Validate())
}

func TestTemplateDetails_UnknownColumnCountIsLeftOut(t *testing.T) {
	entry := TemplateDeleted(uuid.New(), uuid.New(), 0)

	serialized, err := json.Marshal(entry.Details)

	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(serialized), "templates have at least one column, so 0 means the count is unknown")
	assert.NoError(t, entry.Validate())
}

func validBoardDeletion() Entry {
	board := uuid.New()
	return BoardDeleted(uuid.New(), "Ada", board, ReasonDataSubjectRequest, nil,
		BoardDeletionReceipt{BoardID: board, DeletedAt: baseTime, ActorLabel: "Ada", ReasonCode: ReasonDataSubjectRequest}, nil)
}

func validUserDeletion() Entry {
	user := uuid.New()
	return UserDeleted(uuid.New(), "Ada", user, ReasonDataSubjectRequest, new("DSR-118"),
		DeletionReceipt{UserID: user, AccountType: "GOOGLE", DeletedAt: baseTime, ActorLabel: "Ada", ReasonCode: ReasonDataSubjectRequest})
}

func validOwnerTransfer() Entry {
	previous := uuid.New()
	return BoardOwnerTransferred(uuid.New(), uuid.New(), BoardOwnerTransferredDetails{
		NewOwnerID: uuid.New(), PreviousOwnerID: &previous, PreviousOwner: new(PreviousOwnerDemoteToModerator),
	}, nil)
}

func TestDeletionAndTransferConstructors_BuildValidEntries(t *testing.T) {
	user := validUserDeletion()
	board := validBoardDeletion()
	transfer := validOwnerTransfer()

	for _, entry := range []Entry{user, board, transfer} {
		assert.NoError(t, entry.Validate(), entry.Action)
		assert.Equal(t, ActorTypeAdmin, entry.Actor.Type)
	}
	assert.Equal(t, ActionUserDeleted, user.Action)
	assert.Equal(t, TargetTypeUser, user.Target.Type)
	assert.Equal(t, new("Ada"), user.Actor.Label, "deletions keep the name of the admin at that time")
	assert.Equal(t, new(ReasonDataSubjectRequest), user.ReasonCode)
	assert.Equal(t, new("DSR-118"), user.TicketRef)
	assert.Equal(t, ActionBoardDeleted, board.Action)
	assert.Equal(t, TargetTypeBoard, board.Target.Type)
	assert.Equal(t, ActionBoardOwnerTransferred, transfer.Action)
	assert.Equal(t, TargetTypeBoard, transfer.Target.Type)
	assert.Nil(t, transfer.Actor.Label)
	assert.Nil(t, transfer.ReasonCode)
}

func TestEntryValidate_LabelsAndReasonCodesBelongToDeletions(t *testing.T) {
	tests := []struct {
		name   string
		entry  func() Entry
		change func(e *Entry)
	}{
		{name: "label at a role change", entry: validEntry, change: func(e *Entry) { e.Actor.Label = new("Ada") }},
		{name: "label at an owner transfer", entry: validOwnerTransfer, change: func(e *Entry) { e.Actor.Label = new("Ada") }},
		{name: "reason code at a role change", entry: validEntry, change: func(e *Entry) { e.ReasonCode = new(ReasonAbuse) }},
		{name: "reason code at an owner transfer", entry: validOwnerTransfer, change: func(e *Entry) { e.ReasonCode = new(ReasonOther) }},
		{name: "ticket reference at a role change", entry: validEntry, change: func(e *Entry) { e.TicketRef = new("DSR-1") }},
		{name: "abandoned user", entry: validUserDeletion, change: func(e *Entry) { e.ReasonCode = new(ReasonAbandoned) }},
		{name: "user deletion without reason", entry: validUserDeletion, change: func(e *Entry) { e.ReasonCode = nil }},
		{name: "board deletion without reason", entry: validBoardDeletion, change: func(e *Entry) { e.ReasonCode = nil }},
		{name: "unknown handling of the previous owner", entry: validOwnerTransfer, change: func(e *Entry) {
			details := e.Details.(BoardOwnerTransferredDetails)
			details.PreviousOwner = new(PreviousOwnerAction("KEEP"))
			e.Details = details
		}},
		{name: "receipt of a user at a board deletion", entry: validBoardDeletion, change: func(e *Entry) { e.Details = UserDeletedDetails{} }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := tt.entry()
			tt.change(&entry)

			assert.ErrorIs(t, entry.Validate(), ErrInvalidEntry)
		})
	}
}

func TestEntryValidate_TicketReferencesMayAccompanyOwnerTransfers(t *testing.T) {
	entry := validOwnerTransfer()
	entry.TicketRef = new("DSR-7")

	assert.NoError(t, entry.Validate(), "the owner transfer request carries an optional ticket reference")
}

func TestEntryValidate_RejectsControlCharactersAndBlankTicketReferences(t *testing.T) {
	for name, ref := range map[string]string{"nul": "DSR\x00118", "line break inside": "DSR\n118", "tab": "DSR\t1", "blank": "   ", "empty": ""} {
		t.Run(name, func(t *testing.T) {
			entry := validUserDeletion()
			entry.TicketRef = new(ref)

			assert.ErrorIs(t, entry.Validate(), ErrInvalidEntry)
		})
	}
}

func TestEncryptionMaintenanceEntries_AreCommandLineEntriesWithoutTarget(t *testing.T) {
	finished := EncryptionMigrationFinishedDetails{
		Direction: EncryptionDirectionDecrypt, Completed: true, Boards: 3, LockedBoards: 1, DeletedBoards: 1, Notes: 120,
		Changed: 2, Failed: 4, Remaining: 5, BoardKeysDeleted: 3,
	}
	tests := []struct {
		name    string
		entry   Entry
		action  Action
		details string
	}{
		{
			name:    "migration started",
			entry:   EncryptionMigrationStarted(EncryptionDirectionEncrypt, 2, 500),
			action:  ActionEncryptionMigrationStarted,
			details: `{"direction":"encrypt","workers":2,"maxRowsPerSecond":500}`,
		},
		{
			name:    "migration started without a rate limit",
			entry:   EncryptionMigrationStarted(EncryptionDirectionDecrypt, 1, 0),
			action:  ActionEncryptionMigrationStarted,
			details: `{"direction":"decrypt","workers":1}`,
		},
		{
			name:   "migration finished",
			entry:  EncryptionMigrationFinished(finished),
			action: ActionEncryptionMigrationFinished,
			details: `{"direction":"decrypt","completed":true,"boards":3,"lockedBoards":1,"deletedBoards":1,"notes":120,` +
				`"changed":2,"failed":4,"remaining":5,"boardKeysDeleted":3}`,
		},
		{
			name: "interrupted migration",
			entry: EncryptionMigrationFinished(EncryptionMigrationFinishedDetails{
				Direction: EncryptionDirectionEncrypt, Notes: 7, StoppedBy: EncryptionStoppedByInterrupt,
			}),
			action: ActionEncryptionMigrationFinished,
			details: `{"direction":"encrypt","completed":false,"stoppedBy":"interrupt","boards":0,"lockedBoards":0,` +
				`"deletedBoards":0,"notes":7,"changed":0,"failed":0,"remaining":0,"boardKeysDeleted":0}`,
		},
		{
			name: "rewrapped",
			entry: EncryptionRewrapped(EncryptionRewrappedDetails{
				ActiveVersion: 2, Completed: true, Rewrapped: 10, Skipped: 1, Remaining: 0,
			}),
			action:  ActionEncryptionRewrapped,
			details: `{"activeVersion":2,"completed":true,"rewrapped":10,"skipped":1,"remaining":0}`,
		},
		{
			name:    "locked",
			entry:   EncryptionLocked("notes_text_must_be_encrypted"),
			action:  ActionEncryptionLocked,
			details: `{"constraint":"notes_text_must_be_encrypted"}`,
		},
		{
			name:    "unlocked",
			entry:   EncryptionUnlocked("notes_text_must_be_encrypted"),
			action:  ActionEncryptionUnlocked,
			details: `{"constraint":"notes_text_must_be_encrypted"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.action, tt.entry.Action)
			assert.Equal(t, ActorTypeCLI, tt.entry.Actor.Type, "only the command line encrypts stored notes and sets the lock")
			assert.Nil(t, tt.entry.Actor.ID)
			assert.Nil(t, tt.entry.Target)
			assert.Equal(t, OutcomeSuccess, tt.entry.Outcome)
			details, err := json.Marshal(tt.entry.Details)
			require.NoError(t, err)
			assert.JSONEq(t, tt.details, string(details))
			assert.NoError(t, tt.entry.Validate())
		})
	}
}

func TestEncryptionMaintenanceEntries_RejectUnknownDirectionsAndNegativeCounts(t *testing.T) {
	tests := map[string]Entry{
		"unknown direction at the start": EncryptionMigrationStarted("rotate", 1, 0),
		"no worker":                      EncryptionMigrationStarted(EncryptionDirectionEncrypt, 0, 0),
		"unknown direction at the end":   EncryptionMigrationFinished(EncryptionMigrationFinishedDetails{Direction: ""}),
		"negative count": EncryptionMigrationFinished(EncryptionMigrationFinishedDetails{
			Direction: EncryptionDirectionEncrypt, Notes: -1,
		}),
		"lock without constraint": EncryptionLocked(""),
		"stopped although completed": EncryptionMigrationFinished(EncryptionMigrationFinishedDetails{
			Direction: EncryptionDirectionEncrypt, Completed: true, StoppedBy: EncryptionStoppedByError,
		}),
		"unknown stop reason": EncryptionMigrationFinished(EncryptionMigrationFinishedDetails{
			Direction: EncryptionDirectionEncrypt, StoppedBy: "power outage",
		}),
		"negative failed count": EncryptionMigrationFinished(EncryptionMigrationFinishedDetails{
			Direction: EncryptionDirectionEncrypt, Failed: -1,
		}),
		"rewrap without active version": EncryptionRewrapped(EncryptionRewrappedDetails{Rewrapped: 1}),
		"negative rewrap count":         EncryptionRewrapped(EncryptionRewrappedDetails{ActiveVersion: 1, Skipped: -1}),
		"details of another encryption action": {
			Action: ActionEncryptionLocked, Actor: CLIActor(), Outcome: OutcomeSuccess,
			Details: EncryptionMigrationStartedDetails{Direction: EncryptionDirectionEncrypt, Workers: 1},
		},
		"an admin instead of the command line": {
			Action: ActionEncryptionUnlocked, Actor: AdminActor(uuid.New()), Outcome: OutcomeSuccess,
			Details: EncryptionLockDetails{Constraint: "notes_text_must_be_encrypted"},
		},
	}
	for name, entry := range tests {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, entry.Validate(), ErrInvalidEntry)
		})
	}
}
