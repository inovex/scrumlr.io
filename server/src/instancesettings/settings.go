package instancesettings

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Key identifies a single instance setting. The value is used both in the admin API and as the database key.
type Key string

const (
	KeyAnonymousLoginEnabled             Key = "anonymousLoginEnabled"
	KeyAnonymousBoardCreationEnabled     Key = "anonymousBoardCreationEnabled"
	KeyAnonymousJoinEnabled              Key = "anonymousJoinEnabled"
	KeyAnonymousCustomTemplatesEnabled   Key = "anonymousCustomTemplatesEnabled"
	KeyAnonymousHistoryEnabled           Key = "anonymousHistoryEnabled"
	KeyBoardDefaultAccessPolicy          Key = "boardDefaultAccessPolicy"
	KeyBoardDefaultShowAuthors           Key = "boardDefaultShowAuthors"
	KeyBoardDefaultShowNotesOfOtherUsers Key = "boardDefaultShowNotesOfOtherUsers"
	KeyBoardDefaultShowNoteReactions     Key = "boardDefaultShowNoteReactions"
	KeyBoardDefaultAllowStacking         Key = "boardDefaultAllowStacking"
	KeyAllowedAccessPolicies             Key = "allowedAccessPolicies"
)

// Access policies as plain strings, so this package does not depend on the boards package.
const (
	AccessPolicyPublic       = "PUBLIC"
	AccessPolicyByPassphrase = "BY_PASSPHRASE"
	AccessPolicyByInvite     = "BY_INVITE"
)

// CacheTTL is the maximum age of the cached effective settings before they are reloaded from the database.
const CacheTTL = 5 * time.Second

// Effective holds the effective value of every instance setting. The JSON form is the admin API representation.
type Effective struct {
	AnonymousLoginEnabled             bool     `json:"anonymousLoginEnabled"`
	AnonymousBoardCreationEnabled     bool     `json:"anonymousBoardCreationEnabled"`
	AnonymousJoinEnabled              bool     `json:"anonymousJoinEnabled"`
	AnonymousCustomTemplatesEnabled   bool     `json:"anonymousCustomTemplatesEnabled"`
	AnonymousHistoryEnabled           bool     `json:"anonymousHistoryEnabled"`
	BoardDefaultAccessPolicy          string   `json:"boardDefaultAccessPolicy"`
	BoardDefaultShowAuthors           bool     `json:"boardDefaultShowAuthors"`
	BoardDefaultShowNotesOfOtherUsers bool     `json:"boardDefaultShowNotesOfOtherUsers"`
	BoardDefaultShowNoteReactions     bool     `json:"boardDefaultShowNoteReactions"`
	BoardDefaultAllowStacking         bool     `json:"boardDefaultAllowStacking"`
	AllowedAccessPolicies             []string `json:"allowedAccessPolicies"`
}

// AllKeys returns every known setting key in contract order.
func AllKeys() []Key {
	return []Key{
		KeyAnonymousLoginEnabled,
		KeyAnonymousBoardCreationEnabled,
		KeyAnonymousJoinEnabled,
		KeyAnonymousCustomTemplatesEnabled,
		KeyAnonymousHistoryEnabled,
		KeyBoardDefaultAccessPolicy,
		KeyBoardDefaultShowAuthors,
		KeyBoardDefaultShowNotesOfOtherUsers,
		KeyBoardDefaultShowNoteReactions,
		KeyBoardDefaultAllowStacking,
		KeyAllowedAccessPolicies,
	}
}

// Defaults returns the built-in values, which match the behaviour of an instance without any configuration.
func Defaults() Effective {
	return Effective{
		AnonymousLoginEnabled:             true,
		AnonymousBoardCreationEnabled:     true,
		AnonymousJoinEnabled:              true,
		AnonymousCustomTemplatesEnabled:   false,
		AnonymousHistoryEnabled:           false,
		BoardDefaultAccessPolicy:          AccessPolicyPublic,
		BoardDefaultShowAuthors:           true,
		BoardDefaultShowNotesOfOtherUsers: true,
		BoardDefaultShowNoteReactions:     true,
		BoardDefaultAllowStacking:         true,
		AllowedAccessPolicies:             []string{AccessPolicyPublic, AccessPolicyByInvite, AccessPolicyByPassphrase},
	}
}

// LegacyFlags are the values of the deployment flags that used to configure the anonymous access settings.
type LegacyFlags struct {
	DisableAnonymousLogin         bool
	AllowAnonymousBoardCreation   bool
	AllowAnonymousCustomTemplates bool
	AllowAnonymousHistory         bool
}

// LegacyFlagKeys maps the name of a deployment flag to the setting it initialises.
var LegacyFlagKeys = map[string]Key{
	"disable-anonymous-login":          KeyAnonymousLoginEnabled,
	"allow-anonymous-board-creation":   KeyAnonymousBoardCreationEnabled,
	"allow-anonymous-custom-templates": KeyAnonymousCustomTemplatesEnabled,
	"allow-anonymous-history":          KeyAnonymousHistoryEnabled,
}

// InitialFromFlags translates the deployment flag values into initial setting values.
func InitialFromFlags(flags LegacyFlags) map[Key]any {
	return map[Key]any{
		KeyAnonymousLoginEnabled:           !flags.DisableAnonymousLogin,
		KeyAnonymousBoardCreationEnabled:   flags.AllowAnonymousBoardCreation,
		KeyAnonymousCustomTemplatesEnabled: flags.AllowAnonymousCustomTemplates,
		KeyAnonymousHistoryEnabled:         flags.AllowAnonymousHistory,
	}
}

// Reader gives error free access to the effective settings.
type Reader interface {
	Current(ctx context.Context) Effective
}

// LoginMethodChecker reports whether at least one login provider (besides anonymous login) is active.
type LoginMethodChecker interface {
	HasActiveLoginProvider(ctx context.Context) bool
}

// SettingsDatabase persists setting values as JSON per key.
type SettingsDatabase interface {
	// GetAll returns every stored setting value. Keys without a row are absent from the map.
	GetAll(ctx context.Context) (map[Key]json.RawMessage, error)
	// InsertIfAbsent inserts the given values; keys that already have a row keep their stored value.
	InsertIfAbsent(ctx context.Context, values map[Key]json.RawMessage) error
	// Upsert writes all given values in a single transaction (all or nothing).
	Upsert(ctx context.Context, values map[Key]json.RawMessage) error
}

// SettingsService is the service used by the admin API handlers.
type SettingsService interface {
	Reader
	Update(ctx context.Context, patch map[string]json.RawMessage, actor uuid.UUID) (Effective, error)
}
