package auditlog

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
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
	limit := query.Limit
	query.Limit = limit + 1
	rows, err := s.db.List(ctx, query)
	if err != nil {
		return Page{}, err
	}

	page := Page{Entries: []EntryResponse{}, RetentionDays: s.retentionDays}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		cursor := EncodeCursor(Keyset{OccurredAt: last.OccurredAt, ID: last.ID})
		page.NextCursor = &cursor
	}
	if len(rows) == 0 {
		return page, nil
	}

	labels, err := s.lookupLabels(ctx, rows)
	if err != nil {
		return Page{}, err
	}
	for _, row := range rows {
		page.Entries = append(page.Entries, labels.response(row))
	}
	return page, nil
}

func (s *service) Get(ctx context.Context, id uuid.UUID) (EntryResponse, error) {
	row, err := s.db.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return EntryResponse{}, ErrNotFound
	}
	if err != nil {
		return EntryResponse{}, err
	}

	labels, err := s.lookupLabels(ctx, []DatabaseEntry{row})
	if err != nil {
		return EntryResponse{}, err
	}
	entry := labels.response(row)
	if row.Action == ActionUserDeleted || row.Action == ActionBoardDeleted {
		receipt, err := receiptOf(row)
		if err != nil {
			return EntryResponse{}, err
		}
		entry.Receipt = receipt
	}
	return entry, nil
}

// receiptOf returns the receipt stored in the details of a deletion, completed with the id of the entry.
// Without stored receipt there is none.
func receiptOf(row DatabaseEntry) (json.RawMessage, error) {
	var details struct {
		Receipt map[string]json.RawMessage `json:"receipt"`
	}
	if err := json.Unmarshal(row.Details, &details); err != nil {
		return nil, fmt.Errorf("unable to read the receipt of audit log entry %s: %w", row.ID, err)
	}
	if details.Receipt == nil {
		return nil, nil
	}
	auditID, err := json.Marshal(row.ID.String())
	if err != nil {
		return nil, err
	}
	details.Receipt["auditId"] = auditID
	return json.Marshal(details.Receipt)
}

// labels holds the current names of the actors and targets of a page.
type labels struct {
	users     map[uuid.UUID]string
	boards    map[uuid.UUID]string
	providers map[uuid.UUID]string
	templates map[uuid.UUID]string
}

// idSet collects distinct ids in the order they occur.
type idSet struct {
	ids  []uuid.UUID
	seen map[uuid.UUID]bool
}

func (s *idSet) add(id uuid.UUID) {
	if s.seen == nil {
		s.seen = map[uuid.UUID]bool{}
	}
	if !s.seen[id] {
		s.seen[id] = true
		s.ids = append(s.ids, id)
	}
}

// lookupLabels resolves the names of all actors and targets of the rows with one lookup per kind, and only for
// kinds that occur.
func (s *service) lookupLabels(ctx context.Context, rows []DatabaseEntry) (labels, error) {
	var userIDs, boardIDs, providerIDs, templateIDs idSet
	for _, row := range rows {
		if row.ActorID != nil && row.ActorLabel == nil && (row.ActorType == ActorTypeAdmin || row.ActorType == ActorTypeUser) {
			userIDs.add(*row.ActorID)
		}
		if row.TargetType == nil || row.TargetID == nil {
			continue
		}
		id, err := uuid.Parse(*row.TargetID)
		if err != nil {
			// provider slugs and setting keys need no lookup
			continue
		}
		switch *row.TargetType {
		case TargetTypeUser:
			userIDs.add(id)
		case TargetTypeBoard:
			boardIDs.add(id)
		case TargetTypeProvider:
			providerIDs.add(id)
		case TargetTypeTemplate:
			templateIDs.add(id)
		}
	}

	var result labels
	lookups := []struct {
		ids    idSet
		lookup func(context.Context, []uuid.UUID) (map[uuid.UUID]string, error)
		into   *map[uuid.UUID]string
	}{
		{userIDs, s.db.UserNames, &result.users},
		{boardIDs, s.db.BoardNames, &result.boards},
		{providerIDs, s.db.ProviderNames, &result.providers},
		{templateIDs, s.db.TemplateNames, &result.templates},
	}
	for _, l := range lookups {
		if len(l.ids.ids) == 0 {
			continue
		}
		names, err := l.lookup(ctx, l.ids.ids)
		if err != nil {
			return labels{}, fmt.Errorf("unable to resolve the labels of the audit log: %w", err)
		}
		*l.into = names
	}
	return result, nil
}

// response converts a row with the labels resolved at read time.
func (l labels) response(row DatabaseEntry) EntryResponse {
	details := row.Details
	if len(details) == 0 {
		details = json.RawMessage(`{}`)
	}
	return EntryResponse{
		ID:         row.ID,
		OccurredAt: row.OccurredAt,
		Actor:      ActorResponse{Type: row.ActorType, ID: row.ActorID, Label: l.actorLabel(row)},
		Action:     row.Action,
		Target:     l.target(row),
		Outcome:    row.Outcome,
		ReasonCode: row.ReasonCode,
		TicketRef:  row.TicketRef,
		Details:    details,
	}
}

// actorLabel prefers the label stored with a deletion over the current name of the admin.
func (l labels) actorLabel(row DatabaseEntry) *string {
	if row.ActorLabel != nil {
		return row.ActorLabel
	}
	if row.ActorType == ActorTypeCLI {
		return new(CLIActorLabel)
	}
	if row.ActorID == nil {
		return nil
	}
	return nameOf(l.users, *row.ActorID)
}

func (l labels) target(row DatabaseEntry) *TargetResponse {
	if row.TargetType == nil || row.TargetID == nil {
		return nil
	}
	target := &TargetResponse{Type: *row.TargetType, ID: *row.TargetID}
	if *row.TargetType == TargetTypeSetting {
		target.Label = new(*row.TargetID)
		return target
	}
	id, err := uuid.Parse(*row.TargetID)
	if err != nil {
		if *row.TargetType == TargetTypeProvider {
			// providers of the deployment are identified and named by their slug
			target.Label = new(*row.TargetID)
		}
		return target
	}
	switch *row.TargetType {
	case TargetTypeUser:
		target.Label = nameOf(l.users, id)
	case TargetTypeBoard:
		target.Label = nameOf(l.boards, id)
	case TargetTypeProvider:
		target.Label = nameOf(l.providers, id)
	case TargetTypeTemplate:
		target.Label = nameOf(l.templates, id)
	}
	return target
}

func nameOf(names map[uuid.UUID]string, id uuid.UUID) *string {
	name, ok := names[id]
	if !ok {
		return nil
	}
	return &name
}

// cursorLength is the size of a decoded cursor: occurred_at in unix nanoseconds and the id.
const cursorLength = 8 + 16

// EncodeCursor returns the opaque (base64url) cursor for a position.
func EncodeCursor(position Keyset) string {
	buf := make([]byte, cursorLength)
	binary.BigEndian.PutUint64(buf[:8], uint64(position.OccurredAt.UnixNano()))
	copy(buf[8:], position.ID[:])
	return base64.RawURLEncoding.EncodeToString(buf)
}

// DecodeCursor returns the position of a cursor created by EncodeCursor, or ErrInvalidCursor.
func DecodeCursor(cursor string) (Keyset, error) {
	buf, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(buf) != cursorLength {
		return Keyset{}, ErrInvalidCursor
	}
	var id uuid.UUID
	copy(id[:], buf[8:])
	return Keyset{OccurredAt: time.Unix(0, int64(binary.BigEndian.Uint64(buf[:8]))).UTC(), ID: id}, nil
}
