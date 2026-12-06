// Package auditlog records changes made by instance admins (who, when, what, which target) without contents or
// secrets, and lets instance admins read the records filtered and paginated.
package auditlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"uuid"
)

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
	ActionEncryptionModeChanged Action = "encryption.mode_changed"
	// ActionEncryptionMigrationStarted and ActionEncryptionMigrationFinished frame a run of the command line that
	// encrypts or decrypts the stored note texts.
	ActionEncryptionMigrationStarted  Action = "encryption.migration_started"
	ActionEncryptionMigrationFinished Action = "encryption.migration_finished"
	// ActionEncryptionLocked and ActionEncryptionUnlocked record setting and removing the constraint that refuses
	// plaintext note texts.
	ActionEncryptionLocked   Action = "encryption.locked"
	ActionEncryptionUnlocked Action = "encryption.unlocked"
	// ActionEncryptionRewrapped records a run of the command line that wraps the board keys with the active key.
	ActionEncryptionRewrapped Action = "encryption.rewrapped"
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

// maxTextLength is the length of the varchar(64) columns actor_label, target_id and ticket_ref.
const maxTextLength = 64

// actionTargets maps every action to the type of its target; actions without target map to "".
var actionTargets = map[Action]TargetType{
	ActionSettingsUpdated:             TargetTypeSetting,
	ActionProviderCreated:             TargetTypeProvider,
	ActionProviderDeleted:             TargetTypeProvider,
	ActionProviderEnabled:             TargetTypeProvider,
	ActionProviderDisabled:            TargetTypeProvider,
	ActionTemplateCreated:             TargetTypeTemplate,
	ActionTemplateUpdated:             TargetTypeTemplate,
	ActionTemplateDeleted:             TargetTypeTemplate,
	ActionAdminGranted:                TargetTypeUser,
	ActionAdminRevoked:                TargetTypeUser,
	ActionUserSearched:                "",
	ActionUserExported:                TargetTypeUser,
	ActionUserDeleted:                 TargetTypeUser,
	ActionBoardDeleted:                TargetTypeBoard,
	ActionBoardOwnerTransferred:       TargetTypeBoard,
	ActionAccessDenied:                "",
	ActionEncryptionModeChanged:       TargetTypeSetting,
	ActionEncryptionMigrationStarted:  "",
	ActionEncryptionMigrationFinished: "",
	ActionEncryptionLocked:            "",
	ActionEncryptionUnlocked:          "",
	ActionEncryptionRewrapped:         "",
}

// AllActions returns every action that can be written and filtered.
func AllActions() []Action {
	return []Action{
		ActionSettingsUpdated,
		ActionProviderCreated,
		ActionProviderDeleted,
		ActionProviderEnabled,
		ActionProviderDisabled,
		ActionTemplateCreated,
		ActionTemplateUpdated,
		ActionTemplateDeleted,
		ActionAdminGranted,
		ActionAdminRevoked,
		ActionUserSearched,
		ActionUserExported,
		ActionUserDeleted,
		ActionBoardDeleted,
		ActionBoardOwnerTransferred,
		ActionAccessDenied,
		ActionEncryptionModeChanged,
		ActionEncryptionMigrationStarted,
		ActionEncryptionMigrationFinished,
		ActionEncryptionLocked,
		ActionEncryptionUnlocked,
		ActionEncryptionRewrapped,
	}
}

// ParseAction returns the action with the given name or ErrUnknownAction.
func ParseAction(name string) (Action, error) {
	if _, ok := actionTargets[Action(name)]; !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownAction, name)
	}
	return Action(name), nil
}

// Actor is who made a change. Admins and denied users have an id; the command line and the system have none.
// Label is only stored for deletions (the name of the admin at that time).
type Actor struct {
	Type  ActorType
	ID    *uuid.UUID
	Label *string
}

// AdminActor is an instance admin acting through the API.
func AdminActor(id uuid.UUID) Actor {
	return Actor{Type: ActorTypeAdmin, ID: &id}
}

// CLIActor is the operator acting through the server command line.
func CLIActor() Actor {
	return Actor{Type: ActorTypeCLI}
}

// SystemActor is the server itself, e.g. applying its configuration at startup.
func SystemActor() Actor {
	return Actor{Type: ActorTypeSystem}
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

func (SettingsUpdatedDetails) allowedFor(action Action) bool { return action == ActionSettingsUpdated }

// ProviderDetails are the details of provider.created and provider.deleted.
type ProviderDetails struct {
	Slug string `json:"slug"`
	Type string `json:"type"`
}

func (ProviderDetails) allowedFor(action Action) bool {
	return action == ActionProviderCreated || action == ActionProviderDeleted
}

// ProviderToggleDetails are the details of provider.enabled and provider.disabled.
type ProviderToggleDetails struct {
	Slug string `json:"slug"`
}

func (ProviderToggleDetails) allowedFor(action Action) bool {
	return action == ActionProviderEnabled || action == ActionProviderDisabled
}

// TemplateDetails are the details of template.created, template.updated and template.deleted.
// Templates have at least one column, so a ColumnCount of 0 means the count is unknown and is left out.
type TemplateDetails struct {
	ColumnCount int `json:"columnCount,omitempty"`
}

func (TemplateDetails) allowedFor(action Action) bool {
	return action == ActionTemplateCreated || action == ActionTemplateUpdated || action == ActionTemplateDeleted
}

// NoDetails are the (empty) details of admin.granted, admin.revoked and user.exported.
type NoDetails struct{}

func (NoDetails) allowedFor(action Action) bool {
	return action == ActionAdminGranted || action == ActionAdminRevoked || action == ActionUserExported
}

// UserSearchedDetails are the details of user.searched. The search term is never recorded.
type UserSearchedDetails struct {
	MatchedBy   []string `json:"matchedBy"`
	ResultCount int      `json:"resultCount"`
}

func (UserSearchedDetails) allowedFor(action Action) bool { return action == ActionUserSearched }

// AccessDeniedDetails are the details of access.denied: the method and the route pattern, never the query.
type AccessDeniedDetails struct {
	Method string `json:"method"`
	Route  string `json:"route"`
}

func (AccessDeniedDetails) allowedFor(action Action) bool { return action == ActionAccessDenied }

// EncryptionModeChangedDetails are the details of encryption.mode_changed: the stored and the new content
// encryption mode and the server instance that changed it.
type EncryptionModeChangedDetails struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Instance string `json:"instance"`
}

func (EncryptionModeChangedDetails) allowedFor(action Action) bool {
	return action == ActionEncryptionModeChanged
}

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

var reasonCodes = []string{ReasonDataSubjectRequest, ReasonAbuse, ReasonOther, ReasonAbandoned}

var targetTypes = []TargetType{TargetTypeUser, TargetTypeBoard, TargetTypeSetting, TargetTypeProvider, TargetTypeTemplate}

// Validate checks the entry against the rules of its action and returns an error wrapping ErrInvalidEntry.
func (e Entry) Validate() error {
	expectedTarget, known := actionTargets[e.Action]
	if !known {
		return invalid("unknown action %q", e.Action)
	}
	if e.Details == nil || !e.Details.allowedFor(e.Action) {
		return invalid("details %T are not allowed for %s", e.Details, e.Action)
	}
	if v, ok := e.Details.(interface{ validate() error }); ok {
		if err := v.validate(); err != nil {
			return err
		}
	}
	if err := e.validateActor(); err != nil {
		return err
	}
	if err := e.validateTarget(expectedTarget); err != nil {
		return err
	}
	if e.Outcome != "" && e.Outcome != OutcomeSuccess && e.Outcome != OutcomeDenied {
		return invalid("unknown outcome %q", e.Outcome)
	}
	if err := e.validateReason(); err != nil {
		return err
	}
	return e.validateTicketRef()
}

func isDeletion(action Action) bool {
	return action == ActionUserDeleted || action == ActionBoardDeleted
}

// validateReason: deletions need a reason code (ABANDONED only for boards), all other actions have none.
func (e Entry) validateReason() error {
	if !isDeletion(e.Action) {
		if e.ReasonCode != nil {
			return invalid("%s has no reason code", e.Action)
		}
		return nil
	}
	if e.ReasonCode == nil {
		return invalid("%s needs a reason code", e.Action)
	}
	if !slices.Contains(reasonCodes, *e.ReasonCode) {
		return invalid("unknown reason code %q", *e.ReasonCode)
	}
	if *e.ReasonCode == ReasonAbandoned && e.Action != ActionBoardDeleted {
		return invalid("only boards can be deleted as abandoned")
	}
	return nil
}

// validateTicketRef: deletions and owner transfers may carry a trimmed ticket reference of 1 to 64 characters
// without control characters.
func (e Entry) validateTicketRef() error {
	if e.TicketRef == nil {
		return nil
	}
	if !isDeletion(e.Action) && e.Action != ActionBoardOwnerTransferred {
		return invalid("%s has no ticket reference", e.Action)
	}
	ref := *e.TicketRef
	if ref == "" || strings.TrimSpace(ref) != ref || utf8.RuneCountInString(ref) > maxTextLength {
		return invalid("the ticket reference must be trimmed and have 1 to %d characters", maxTextLength)
	}
	if strings.ContainsFunc(ref, unicode.IsControl) {
		return invalid("the ticket reference contains control characters")
	}
	return nil
}

// isCommandLineAction reports whether only the server command line records the action.
func isCommandLineAction(action Action) bool {
	switch action {
	case ActionEncryptionMigrationStarted, ActionEncryptionMigrationFinished, ActionEncryptionLocked, ActionEncryptionUnlocked,
		ActionEncryptionRewrapped:
		return true
	}
	return false
}

func (e Entry) validateActor() error {
	if isCommandLineAction(e.Action) && e.Actor.Type != ActorTypeCLI {
		return invalid("%s is only recorded by the command line", e.Action)
	}
	switch e.Actor.Type {
	case ActorTypeAdmin:
		if e.Actor.ID == nil {
			return invalid("an admin actor needs an id")
		}
	case ActorTypeUser:
		if e.Action != ActionAccessDenied {
			return invalid("a user without admin role can only be denied access")
		}
		if e.Actor.ID == nil {
			return invalid("a denied user needs an id")
		}
	case ActorTypeCLI, ActorTypeSystem:
		if e.Actor.ID != nil {
			return invalid("the %s actor has no id", e.Actor.Type)
		}
	default:
		return invalid("unknown actor type %q", e.Actor.Type)
	}
	if e.Actor.Label != nil {
		if !isDeletion(e.Action) {
			return invalid("only deletions store the name of the actor")
		}
		if utf8.RuneCountInString(*e.Actor.Label) > maxTextLength {
			return invalid("actor label longer than %d characters", maxTextLength)
		}
	}
	return nil
}

func (e Entry) validateTarget(expected TargetType) error {
	if expected == "" {
		if e.Target != nil {
			return invalid("%s has no target", e.Action)
		}
		return nil
	}
	if e.Target == nil {
		return invalid("%s needs a target", e.Action)
	}
	if !slices.Contains(targetTypes, e.Target.Type) || e.Target.Type != expected {
		return invalid("target type %q is not allowed for %s", e.Target.Type, e.Action)
	}
	if e.Target.ID == "" || utf8.RuneCountInString(e.Target.ID) > maxTextLength {
		return invalid("the target id must have 1 to %d characters", maxTextLength)
	}
	return nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidEntry, fmt.Sprintf(format, args...))
}

func adminEntry(action Action, actor uuid.UUID, target *Target, details Details) Entry {
	return Entry{Action: action, Actor: AdminActor(actor), Target: target, Outcome: OutcomeSuccess, Details: details}
}

// SettingsUpdated records the change of a single instance setting.
func SettingsUpdated(actor uuid.UUID, key string, oldValue, newValue json.RawMessage) Entry {
	return adminEntry(ActionSettingsUpdated, actor, &Target{Type: TargetTypeSetting, ID: key},
		SettingsUpdatedDetails{Key: key, OldValue: oldValue, NewValue: newValue})
}

// ProviderCreated records a new custom login provider.
func ProviderCreated(actor uuid.UUID, providerID uuid.UUID, slug, providerType string) Entry {
	return adminEntry(ActionProviderCreated, actor, &Target{Type: TargetTypeProvider, ID: providerID.String()},
		ProviderDetails{Slug: slug, Type: providerType})
}

// ProviderDeleted records the removal of a custom login provider.
func ProviderDeleted(actor uuid.UUID, providerID uuid.UUID, slug, providerType string) Entry {
	return adminEntry(ActionProviderDeleted, actor, &Target{Type: TargetTypeProvider, ID: providerID.String()},
		ProviderDetails{Slug: slug, Type: providerType})
}

// ProviderEnabled records enabling a login provider. target is the provider UUID, or the slug for providers
// configured by the deployment.
func ProviderEnabled(actor uuid.UUID, target, slug string) Entry {
	return adminEntry(ActionProviderEnabled, actor, &Target{Type: TargetTypeProvider, ID: target}, ProviderToggleDetails{Slug: slug})
}

// ProviderDisabled records disabling a login provider. target is the provider UUID, or the slug for providers
// configured by the deployment.
func ProviderDisabled(actor uuid.UUID, target, slug string) Entry {
	return adminEntry(ActionProviderDisabled, actor, &Target{Type: TargetTypeProvider, ID: target}, ProviderToggleDetails{Slug: slug})
}

// TemplateCreated records a new instance template.
func TemplateCreated(actor uuid.UUID, templateID uuid.UUID, columnCount int) Entry {
	return adminEntry(ActionTemplateCreated, actor, &Target{Type: TargetTypeTemplate, ID: templateID.String()}, TemplateDetails{ColumnCount: columnCount})
}

// TemplateUpdated records a replaced instance template.
func TemplateUpdated(actor uuid.UUID, templateID uuid.UUID, columnCount int) Entry {
	return adminEntry(ActionTemplateUpdated, actor, &Target{Type: TargetTypeTemplate, ID: templateID.String()}, TemplateDetails{ColumnCount: columnCount})
}

// TemplateDeleted records a deleted instance template. A columnCount of 0 records the deletion without count
// (e.g. when the template could not be read before it was deleted).
func TemplateDeleted(actor uuid.UUID, templateID uuid.UUID, columnCount int) Entry {
	return adminEntry(ActionTemplateDeleted, actor, &Target{Type: TargetTypeTemplate, ID: templateID.String()}, TemplateDetails{ColumnCount: columnCount})
}

// AdminGranted records granting the instance admin role.
func AdminGranted(actor Actor, userID uuid.UUID) Entry {
	return Entry{Action: ActionAdminGranted, Actor: actor, Target: &Target{Type: TargetTypeUser, ID: userID.String()}, Outcome: OutcomeSuccess, Details: NoDetails{}}
}

// AdminRevoked records removing the instance admin role.
func AdminRevoked(actor Actor, userID uuid.UUID) Entry {
	return Entry{Action: ActionAdminRevoked, Actor: actor, Target: &Target{Type: TargetTypeUser, ID: userID.String()}, Outcome: OutcomeSuccess, Details: NoDetails{}}
}

// AccessDenied records a signed-in user without the admin role trying to use the admin area.
func AccessDenied(userID uuid.UUID, method, route string) Entry {
	return Entry{
		Action:  ActionAccessDenied,
		Actor:   Actor{Type: ActorTypeUser, ID: &userID},
		Outcome: OutcomeDenied,
		Details: AccessDeniedDetails{Method: method, Route: route},
	}
}

// EncryptionModeSettingKey is the target id of encryption.mode_changed.
const EncryptionModeSettingKey = "contentEncryptionMode"

// EncryptionModeChanged records the server instance switching the content encryption mode at startup.
func EncryptionModeChanged(from, to, instance string) Entry {
	return Entry{
		Action:  ActionEncryptionModeChanged,
		Actor:   SystemActor(),
		Target:  &Target{Type: TargetTypeSetting, ID: EncryptionModeSettingKey},
		Outcome: OutcomeSuccess,
		Details: EncryptionModeChangedDetails{From: from, To: to, Instance: instance},
	}
}

// Directions of encryption.migration_started and encryption.migration_finished.
const (
	EncryptionDirectionEncrypt = "encrypt"
	EncryptionDirectionDecrypt = "decrypt"
)

// EncryptionMigrationStartedDetails are the details of encryption.migration_started: the direction and the
// throttling of the run.
type EncryptionMigrationStartedDetails struct {
	Direction        string `json:"direction"`
	Workers          int    `json:"workers"`
	MaxRowsPerSecond int    `json:"maxRowsPerSecond,omitempty"`
}

func (EncryptionMigrationStartedDetails) allowedFor(action Action) bool {
	return action == ActionEncryptionMigrationStarted
}

func (d EncryptionMigrationStartedDetails) validate() error {
	if err := validateDirection(d.Direction); err != nil {
		return err
	}
	if d.Workers < 1 || d.MaxRowsPerSecond < 0 {
		return invalid("a migration needs at least one worker and a rate limit of zero or more")
	}
	return nil
}

func validateDirection(direction string) error {
	if direction != EncryptionDirectionEncrypt && direction != EncryptionDirectionDecrypt {
		return invalid("unknown migration direction %q", direction)
	}
	return nil
}

// EncryptionMigrationFinishedDetails are the details of encryption.migration_finished: the counters of the run.
// Completed is false when the run stopped early or left notes it could not convert; the counters then describe
// the work done so far. StoppedBy names why a run stopped early: an error or an interrupt. The outcome of the
// entry stays SUCCESS, because the audit log only knows SUCCESS and DENIED; Completed and StoppedBy tell an
// unfinished run apart.
type EncryptionMigrationFinishedDetails struct {
	Direction        string `json:"direction"`
	Completed        bool   `json:"completed"`
	StoppedBy        string `json:"stoppedBy,omitempty"`
	Boards           int    `json:"boards"`
	LockedBoards     int    `json:"lockedBoards"`
	DeletedBoards    int    `json:"deletedBoards"`
	Notes            int    `json:"notes"`
	Changed          int    `json:"changed"`
	Failed           int    `json:"failed"`
	Remaining        int    `json:"remaining"`
	BoardKeysDeleted int    `json:"boardKeysDeleted"`
}

// Reasons why a migration stopped before it completed.
const (
	EncryptionStoppedByError     = "error"
	EncryptionStoppedByInterrupt = "interrupt"
)

// EncryptionRewrappedDetails are the details of encryption.rewrapped: the active key version and the counters of
// the run. Completed is false when the run stopped before every board key was wrapped with the active key.
type EncryptionRewrappedDetails struct {
	ActiveVersion uint32 `json:"activeVersion"`
	Completed     bool   `json:"completed"`
	Rewrapped     int    `json:"rewrapped"`
	Skipped       int    `json:"skipped"`
	Remaining     int    `json:"remaining"`
}

func (EncryptionRewrappedDetails) allowedFor(action Action) bool {
	return action == ActionEncryptionRewrapped
}

func (d EncryptionRewrappedDetails) validate() error {
	if d.ActiveVersion == 0 {
		return invalid("a rewrap needs the active key version")
	}
	for _, count := range []int{d.Rewrapped, d.Skipped, d.Remaining} {
		if count < 0 {
			return invalid("the counters of a rewrap cannot be negative")
		}
	}
	return nil
}

// EncryptionRewrapped records a run that wrapped the board keys with the active key.
func EncryptionRewrapped(details EncryptionRewrappedDetails) Entry {
	return cliEntry(ActionEncryptionRewrapped, details)
}

func (EncryptionMigrationFinishedDetails) allowedFor(action Action) bool {
	return action == ActionEncryptionMigrationFinished
}

func (d EncryptionMigrationFinishedDetails) validate() error {
	if err := validateDirection(d.Direction); err != nil {
		return err
	}
	switch d.StoppedBy {
	case "":
	case EncryptionStoppedByError, EncryptionStoppedByInterrupt:
		if d.Completed {
			return invalid("a completed migration cannot have stopped early")
		}
	default:
		return invalid("a migration stops by %q or %q", EncryptionStoppedByError, EncryptionStoppedByInterrupt)
	}
	counts := []int{d.Boards, d.LockedBoards, d.DeletedBoards, d.Notes, d.Changed, d.Failed, d.Remaining, d.BoardKeysDeleted}
	for _, count := range counts {
		if count < 0 {
			return invalid("the counters of a migration cannot be negative")
		}
	}
	return nil
}

// EncryptionLockDetails are the details of encryption.locked and encryption.unlocked: the name of the constraint.
type EncryptionLockDetails struct {
	Constraint string `json:"constraint"`
}

func (EncryptionLockDetails) allowedFor(action Action) bool {
	return action == ActionEncryptionLocked || action == ActionEncryptionUnlocked
}

func (d EncryptionLockDetails) validate() error {
	if d.Constraint == "" || utf8.RuneCountInString(d.Constraint) > maxTextLength {
		return invalid("the constraint name must have 1 to %d characters", maxTextLength)
	}
	return nil
}

// EncryptionMigrationStarted records the start of a run that encrypts or decrypts the stored note texts.
func EncryptionMigrationStarted(direction string, workers, maxRowsPerSecond int) Entry {
	return cliEntry(ActionEncryptionMigrationStarted,
		EncryptionMigrationStartedDetails{Direction: direction, Workers: workers, MaxRowsPerSecond: maxRowsPerSecond})
}

func cliEntry(action Action, details Details) Entry {
	return Entry{Action: action, Actor: CLIActor(), Outcome: OutcomeSuccess, Details: details}
}

// EncryptionMigrationFinished records the end of a run that encrypts or decrypts the stored note texts.
func EncryptionMigrationFinished(details EncryptionMigrationFinishedDetails) Entry {
	return cliEntry(ActionEncryptionMigrationFinished, details)
}

// EncryptionLocked records setting the constraint that refuses plaintext note texts.
func EncryptionLocked(constraint string) Entry {
	return cliEntry(ActionEncryptionLocked, EncryptionLockDetails{Constraint: constraint})
}

// EncryptionUnlocked records removing the constraint that refuses plaintext note texts.
func EncryptionUnlocked(constraint string) Entry {
	return cliEntry(ActionEncryptionUnlocked, EncryptionLockDetails{Constraint: constraint})
}
