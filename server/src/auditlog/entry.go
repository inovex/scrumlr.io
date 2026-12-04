// Package auditlog records changes made by instance admins (who, when, what, which target) without contents or
// secrets, and lets instance admins read the records filtered and paginated.
package auditlog

import (
	"encoding/json"
	"errors"

	"uuid"
)

// errNotImplemented is returned by functions that are not implemented yet.
var errNotImplemented = errors.New("not implemented")

// Action is the kind of a recorded change. Only the actions listed in AllActions can be written or filtered.
type Action string

const (
	ActionSettingsUpdated       Action = "settings.updated"
	ActionProviderCreated       Action = "provider.created"
	ActionProviderDeleted       Action = "provider.deleted"
	ActionProviderEnabled       Action = "provider.enabled"
	ActionProviderDisabled      Action = "provider.disabled"
	ActionTemplateCreated       Action = "template.created"
	ActionTemplateUpdated       Action = "template.updated"
	ActionTemplateDeleted       Action = "template.deleted"
	ActionAdminGranted          Action = "admin.granted"
	ActionAdminRevoked          Action = "admin.revoked"
	ActionUserSearched          Action = "user.searched"
	ActionUserExported          Action = "user.exported"
	ActionUserDeleted           Action = "user.deleted"
	ActionBoardDeleted          Action = "board.deleted"
	ActionBoardOwnerTransferred Action = "board.owner_transferred"
	ActionAccessDenied          Action = "access.denied"
)

// ActorType tells who made a change.
type ActorType string

const (
	ActorTypeAdmin  ActorType = "ADMIN"
	ActorTypeCLI    ActorType = "CLI"
	ActorTypeSystem ActorType = "SYSTEM"
	// ActorTypeUser is a signed-in user without the admin role; only used for access.denied.
	ActorTypeUser ActorType = "USER"
)

// CLIActorLabel is the label shown for changes made with the server command line.
const CLIActorLabel = "Server CLI"

// TargetType tells what kind of object a change was made to.
type TargetType string

const (
	TargetTypeUser     TargetType = "USER"
	TargetTypeBoard    TargetType = "BOARD"
	TargetTypeSetting  TargetType = "SETTING"
	TargetTypeProvider TargetType = "PROVIDER"
	TargetTypeTemplate TargetType = "TEMPLATE"
)

// Outcome tells whether a change was made or refused.
type Outcome string

const (
	OutcomeSuccess Outcome = "SUCCESS"
	OutcomeDenied  Outcome = "DENIED"
)

// Reason codes of deletions.
const (
	ReasonDataSubjectRequest = "DATA_SUBJECT_REQUEST"
	ReasonAbuse              = "ABUSE"
	ReasonOther              = "OTHER"
	ReasonAbandoned          = "ABANDONED"
)

var (
	// ErrInvalidEntry is returned when an entry does not satisfy the rules of its action.
	ErrInvalidEntry = errors.New("invalid audit log entry")
	// ErrUnknownAction is returned for an action that is not in AllActions.
	ErrUnknownAction = errors.New("unknown audit log action")
)

// AllActions returns every action that can be written and filtered.
func AllActions() []Action {
	return nil
}

// ParseAction returns the action with the given name or ErrUnknownAction.
func ParseAction(name string) (Action, error) {
	return "", errNotImplemented
}

// Actor is who made a change. Admins have an id; the command line and the system have none.
// Label is only stored for deletions (the name of the admin at that time).
type Actor struct {
	Type  ActorType
	ID    *uuid.UUID
	Label *string
}

// AdminActor is an instance admin acting through the API.
func AdminActor(id uuid.UUID) Actor {
	return Actor{}
}

// CLIActor is the operator acting through the server command line.
func CLIActor() Actor {
	return Actor{}
}

// Target is the object a change was made to. ID is a UUID, a provider slug or a setting key.
type Target struct {
	Type TargetType
	ID   string
}

// Details holds the action specific facts of an entry. Only the types of this package implement it, so that
// no free form data (e.g. request bodies) can end up in the audit log.
type Details interface {
	allowedFor(action Action) bool
}

// SettingsUpdatedDetails are the details of settings.updated, one entry per changed key.
type SettingsUpdatedDetails struct {
	Key      string          `json:"key"`
	OldValue json.RawMessage `json:"oldValue"`
	NewValue json.RawMessage `json:"newValue"`
}

func (SettingsUpdatedDetails) allowedFor(Action) bool { return false }

// ProviderDetails are the details of provider.created and provider.deleted.
type ProviderDetails struct {
	Slug string `json:"slug"`
	Type string `json:"type"`
}

func (ProviderDetails) allowedFor(Action) bool { return false }

// ProviderToggleDetails are the details of provider.enabled and provider.disabled.
type ProviderToggleDetails struct {
	Slug string `json:"slug"`
}

func (ProviderToggleDetails) allowedFor(Action) bool { return false }

// TemplateDetails are the details of template.created, template.updated and template.deleted.
type TemplateDetails struct {
	ColumnCount int `json:"columnCount"`
}

func (TemplateDetails) allowedFor(Action) bool { return false }

// NoDetails are the (empty) details of admin.granted, admin.revoked and user.exported.
type NoDetails struct{}

func (NoDetails) allowedFor(Action) bool { return false }

// UserSearchedDetails are the details of user.searched. The search term is never recorded.
type UserSearchedDetails struct {
	MatchedBy   []string `json:"matchedBy"`
	ResultCount int      `json:"resultCount"`
}

func (UserSearchedDetails) allowedFor(Action) bool { return false }

// AccessDeniedDetails are the details of access.denied: the method and the route pattern, never the query.
type AccessDeniedDetails struct {
	Method string `json:"method"`
	Route  string `json:"route"`
}

func (AccessDeniedDetails) allowedFor(Action) bool { return false }

// Entry is a change to be written to the audit log.
type Entry struct {
	Action Action
	Actor  Actor
	// Target is nil for actions without a target (user.searched, access.denied).
	Target *Target
	// Outcome defaults to OutcomeSuccess when empty.
	Outcome    Outcome
	ReasonCode *string
	TicketRef  *string
	Details    Details
}

// Validate checks the entry against the rules of its action and returns an error wrapping ErrInvalidEntry.
func (e Entry) Validate() error {
	return errNotImplemented
}

// SettingsUpdated records the change of a single instance setting.
func SettingsUpdated(actor uuid.UUID, key string, oldValue, newValue json.RawMessage) Entry {
	return Entry{}
}

// ProviderCreated records a new custom login provider.
func ProviderCreated(actor uuid.UUID, providerID uuid.UUID, slug, providerType string) Entry {
	return Entry{}
}

// ProviderDeleted records the removal of a custom login provider.
func ProviderDeleted(actor uuid.UUID, providerID uuid.UUID, slug, providerType string) Entry {
	return Entry{}
}

// ProviderEnabled records enabling a login provider. target is the provider UUID, or the slug for providers
// configured by the deployment.
func ProviderEnabled(actor uuid.UUID, target, slug string) Entry {
	return Entry{}
}

// ProviderDisabled records disabling a login provider. target is the provider UUID, or the slug for providers
// configured by the deployment.
func ProviderDisabled(actor uuid.UUID, target, slug string) Entry {
	return Entry{}
}

// TemplateCreated records a new instance template.
func TemplateCreated(actor uuid.UUID, templateID uuid.UUID, columnCount int) Entry {
	return Entry{}
}

// TemplateUpdated records a replaced instance template.
func TemplateUpdated(actor uuid.UUID, templateID uuid.UUID, columnCount int) Entry {
	return Entry{}
}

// TemplateDeleted records a deleted instance template.
func TemplateDeleted(actor uuid.UUID, templateID uuid.UUID, columnCount int) Entry {
	return Entry{}
}

// AdminGranted records granting the instance admin role.
func AdminGranted(actor Actor, userID uuid.UUID) Entry {
	return Entry{}
}

// AdminRevoked records removing the instance admin role.
func AdminRevoked(actor Actor, userID uuid.UUID) Entry {
	return Entry{}
}

// AccessDenied records a signed-in user without the admin role trying to use the admin area.
func AccessDenied(userID uuid.UUID, method, route string) Entry {
	return Entry{}
}
