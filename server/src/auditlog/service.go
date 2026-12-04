package auditlog

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"uuid"
)

// DefaultRetentionDays is the retention shown to admins if none is configured.
const DefaultRetentionDays = 365

// DefaultLimit and MaxLimit bound the page size of GET /admin/audit-log.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

var (
	// ErrNotFound is returned for an unknown entry.
	ErrNotFound = errors.New("audit log entry not found")
	// ErrInvalidCursor is returned for a cursor that was not created by the server.
	ErrInvalidCursor = errors.New("invalid cursor")
)

// ActorResponse is the actor of an entry as shown to admins. Label is resolved when the entry is read.
type ActorResponse struct {
	Type  ActorType  `json:"type"`
	ID    *uuid.UUID `json:"id"`
	Label *string    `json:"label"`
}

// TargetResponse is the target of an entry as shown to admins. Label is null if the object no longer exists.
type TargetResponse struct {
	Type  TargetType `json:"type"`
	ID    string     `json:"id"`
	Label *string    `json:"label"`
}

// EntryResponse is an entry of GET /admin/audit-log and the body of GET /admin/audit-log/{id}.
type EntryResponse struct {
	ID         uuid.UUID       `json:"id"`
	OccurredAt time.Time       `json:"occurredAt"`
	Actor      ActorResponse   `json:"actor"`
	Action     Action          `json:"action"`
	Target     *TargetResponse `json:"target"`
	Outcome    Outcome         `json:"outcome"`
	ReasonCode *string         `json:"reasonCode"`
	TicketRef  *string         `json:"ticketRef"`
	Details    json.RawMessage `json:"details"`
	// Receipt is only set by Get for user.deleted and board.deleted.
	Receipt json.RawMessage `json:"receipt,omitempty"`
}

// Page is the body of GET /admin/audit-log.
type Page struct {
	Entries       []EntryResponse `json:"entries"`
	NextCursor    *string         `json:"nextCursor"`
	RetentionDays int             `json:"retentionDays"`
}

// Service reads the audit log for admins.
type Service interface {
	// List returns a page of entries, newest first, with labels resolved at read time.
	List(ctx context.Context, query ListQuery) (Page, error)
	// Get returns a single entry; ErrNotFound if there is none.
	Get(ctx context.Context, id uuid.UUID) (EntryResponse, error)
}

type service struct {
	db            Database
	retentionDays int
}

// NewService returns the Service; retentionDays is only shown to admins.
func NewService(db Database, retentionDays int) Service {
	return &service{db: db, retentionDays: retentionDays}
}

func (s *service) List(ctx context.Context, query ListQuery) (Page, error) {
	return Page{}, errNotImplemented
}

func (s *service) Get(ctx context.Context, id uuid.UUID) (EntryResponse, error) {
	return EntryResponse{}, errNotImplemented
}

// EncodeCursor returns the opaque (base64url) cursor for a position.
func EncodeCursor(position Keyset) string {
	return ""
}

// DecodeCursor returns the position of a cursor created by EncodeCursor, or ErrInvalidCursor.
func DecodeCursor(cursor string) (Keyset, error) {
	return Keyset{}, errNotImplemented
}
