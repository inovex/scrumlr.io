package adminlookup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"uuid"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// Service finds users and boards for admins.
type Service interface {
	// SearchUsers finds users by the query and records user.searched (without the term) before answering; if the
	// audit entry cannot be written, it returns an error and no users.
	SearchUsers(ctx context.Context, actor uuid.UUID, query SearchQuery) (SearchResult, error)
	// GetUser returns the detail of a user; ErrUserNotFound if there is none.
	GetUser(ctx context.Context, actor uuid.UUID, id uuid.UUID) (UserDetail, error)
	// ListUserBoards returns a page of the boards of a user; ErrUserNotFound if there is none.
	ListUserBoards(ctx context.Context, userID uuid.UUID, page PageRequest) (UserBoardsPage, error)
	// FindBoard returns the board with the id, or no board. Not audited.
	FindBoard(ctx context.Context, id uuid.UUID) (BoardMatches, error)
	// ListOrphanedBoards returns a page of the boards without OWNER session.
	ListOrphanedBoards(ctx context.Context, page PageRequest) (BoardsPage, error)
	// GetBoard returns the detail of a board; ErrBoardNotFound if there is none.
	GetBoard(ctx context.Context, id uuid.UUID) (BoardDetail, error)
	// ListParticipants returns a page of the participants of a board; ErrBoardNotFound if there is none.
	ListParticipants(ctx context.Context, boardID uuid.UUID, page PageRequest) (ParticipantsPage, error)
}

type service struct {
	db    Database
	audit auditlog.Writer
}

// NewService returns the Service reading from db and recording searches with audit.
func NewService(db Database, audit auditlog.Writer) Service {
	return &service{db: db, audit: audit}
}

func (s *service) SearchUsers(ctx context.Context, actor uuid.UUID, query SearchQuery) (SearchResult, error) {
	result, err := s.search(ctx, query)
	if err != nil {
		return SearchResult{}, err
	}

	// fail closed: nothing is revealed without the audit entry
	if _, err := s.audit.Write(ctx, userSearched(actor, result)); err != nil {
		return SearchResult{}, fmt.Errorf("record the search: %w", err)
	}
	return result, nil
}

// search finds the users of the query. The account type only filters the name search: ids, subjects and board
// links are exact lookups that always find their user.
func (s *service) search(ctx context.Context, query SearchQuery) (SearchResult, error) {
	result := SearchResult{Users: []UserHit{}}
	switch query.Kind {
	case QueryByID:
		user, err := s.db.GetUser(ctx, query.ID)
		if err == nil {
			result.Users = append(result.Users, userHit(user, MatchedByID))
			return result, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return SearchResult{}, fmt.Errorf("find user by id: %w", err)
		}
		return s.withBoardMatch(ctx, result, query.ID)
	case QueryByBoardLink:
		return s.withBoardMatch(ctx, result, query.ID)
	case QueryBySubject:
		found, err := s.db.FindUsersBySubject(ctx, query.Subject)
		if err != nil {
			return SearchResult{}, fmt.Errorf("find users by subject: %w", err)
		}
		for _, user := range found {
			result.Users = append(result.Users, userHit(user, MatchedByProviderSubject))
		}
		return result, nil
	case QueryByName:
		found, err := s.db.FindUsersByNamePrefix(ctx, query.NamePrefix, query.AccountType, MaxSearchResults+1)
		if err != nil {
			return SearchResult{}, fmt.Errorf("find users by name: %w", err)
		}
		if len(found) > MaxSearchResults {
			found = found[:MaxSearchResults]
			result.Truncated = true
		}
		for _, user := range found {
			result.Users = append(result.Users, userHit(user, MatchedByName))
		}
		return result, nil
	}
	return SearchResult{}, fmt.Errorf("unknown kind of search: %d", query.Kind)
}

func (s *service) withBoardMatch(ctx context.Context, result SearchResult, id uuid.UUID) (SearchResult, error) {
	board, err := s.db.GetBoard(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return SearchResult{}, fmt.Errorf("find board by id: %w", err)
	}
	result.BoardMatch = &BoardRef{ID: board.ID, Name: board.Name}
	return result, nil
}

// userSearched records how users were found and how many were returned, never the term or the users.
func userSearched(actor uuid.UUID, result SearchResult) auditlog.Entry {
	matchedBy := []string{}
	for _, hit := range result.Users {
		if !containsString(matchedBy, string(hit.MatchedBy)) {
			matchedBy = append(matchedBy, string(hit.MatchedBy))
		}
	}
	if result.BoardMatch != nil {
		matchedBy = append(matchedBy, string(MatchedByBoard))
	}
	return auditlog.Entry{
		Action:  auditlog.ActionUserSearched,
		Actor:   auditlog.AdminActor(actor),
		Outcome: auditlog.OutcomeSuccess,
		Details: auditlog.UserSearchedDetails{MatchedBy: matchedBy, ResultCount: len(result.Users)},
	}
}

func containsString(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

func userHit(user DatabaseUser, matchedBy MatchedBy) UserHit {
	return UserHit{
		ID:           user.ID,
		Name:         user.Name,
		AccountType:  user.AccountType,
		ProviderName: providerName(user.AccountType, user.OIDCProviderID, user.OIDCProviderSlug),
		CreatedAt:    user.CreatedAt,
		BoardCount:   user.BoardCount,
		InstanceRole: effectiveInstanceRole(user),
		MatchedBy:    matchedBy,
	}
}

// providerName is the slug of an OIDC provider ("oidc" for the provider of the deployment, nil for deleted
// providers), the lower case account type for the other providers and nil for anonymous users.
func providerName(accountType common.AccountType, oidcProviderID *uuid.UUID, oidcProviderSlug *string) *string {
	switch accountType {
	case common.Anonymous:
		return nil
	case common.TypeOIDC:
		if oidcProviderID != nil && *oidcProviderID == users.DeploymentOIDCProviderID {
			name := strings.ToLower(string(common.TypeOIDC))
			return &name
		}
		return oidcProviderSlug
	}
	name := strings.ToLower(string(accountType))
	return &name
}

// effectiveInstanceRole is the stored role, except for anonymous users, who are never admins.
func effectiveInstanceRole(user DatabaseUser) users.InstanceRole {
	if user.InstanceRole == users.InstanceRoleAdmin && user.AccountType != common.Anonymous {
		return users.InstanceRoleAdmin
	}
	return users.InstanceRoleUser
}

// subjectHint masks a subject to its last four characters; shorter subjects are masked completely.
func subjectHint(subject string) string {
	const visible = 4
	runes := []rune(subject)
	if len(runes) <= visible {
		return "…"
	}
	return "…" + string(runes[len(runes)-visible:])
}

func (s *service) GetUser(ctx context.Context, actor uuid.UUID, id uuid.UUID) (UserDetail, error) {
	user, err := s.getUser(ctx, id)
	if err != nil {
		return UserDetail{}, err
	}
	stored, err := s.db.GetIdentities(ctx, id)
	if err != nil {
		return UserDetail{}, fmt.Errorf("get identities: %w", err)
	}
	counts, err := s.db.GetUserCounts(ctx, id)
	if err != nil {
		return UserDetail{}, fmt.Errorf("get counts: %w", err)
	}

	identities := make([]Identity, 0, len(stored))
	for _, identity := range stored {
		identities = append(identities, Identity{
			ProviderType: identity.ProviderType,
			ProviderName: providerName(identity.ProviderType, identity.OIDCProviderID, identity.OIDCProviderSlug),
			SubjectHint:  subjectHint(identity.Subject),
		})
	}
	return UserDetail{
		ID:           user.ID,
		Name:         user.Name,
		AccountType:  user.AccountType,
		InstanceRole: effectiveInstanceRole(user),
		BoardCount:   user.BoardCount,
		CreatedAt:    user.CreatedAt,
		Current:      user.ID == actor,
		Identities:   identities,
		Counts:       counts,
	}, nil
}

func (s *service) getUser(ctx context.Context, id uuid.UUID) (DatabaseUser, error) {
	user, err := s.db.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseUser{}, ErrUserNotFound
	}
	if err != nil {
		return DatabaseUser{}, fmt.Errorf("get user: %w", err)
	}
	return user, nil
}

func (s *service) getBoard(ctx context.Context, id uuid.UUID) (DatabaseBoard, error) {
	board, err := s.db.GetBoard(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseBoard{}, ErrBoardNotFound
	}
	if err != nil {
		return DatabaseBoard{}, fmt.Errorf("get board: %w", err)
	}
	return board, nil
}

func (s *service) ListUserBoards(ctx context.Context, userID uuid.UUID, page PageRequest) (UserBoardsPage, error) {
	if _, err := s.getUser(ctx, userID); err != nil {
		return UserBoardsPage{}, err
	}
	limit := limitOf(page, DefaultUserBoardsLimit)
	rows, err := s.db.ListUserBoards(ctx, userID, page.After, limit+1)
	if err != nil {
		return UserBoardsPage{}, fmt.Errorf("list boards of user: %w", err)
	}

	rows, next := cut(rows, limit, func(row DatabaseUserBoard) Keyset { return Keyset{At: row.JoinedAt, ID: row.ID} })
	boards := make([]UserBoard, 0, len(rows))
	for _, row := range rows {
		boards = append(boards, UserBoard{
			ID:               row.ID,
			Name:             row.Name,
			Role:             row.Role,
			JoinedAt:         row.JoinedAt,
			SoleOwner:        row.Role == role.OwnerRole && row.OwnerCount <= 1,
			ParticipantCount: row.ParticipantCount,
		})
	}
	return UserBoardsPage{Boards: boards, NextCursor: next}, nil
}

func (s *service) FindBoard(ctx context.Context, id uuid.UUID) (BoardMatches, error) {
	board, err := s.getBoard(ctx, id)
	if errors.Is(err, ErrBoardNotFound) {
		return BoardMatches{Boards: []BoardSummary{}}, nil
	}
	if err != nil {
		return BoardMatches{}, err
	}
	return BoardMatches{Boards: []BoardSummary{boardSummary(board)}}, nil
}

func (s *service) ListOrphanedBoards(ctx context.Context, page PageRequest) (BoardsPage, error) {
	limit := limitOf(page, DefaultOrphanedBoardsLimit)
	rows, err := s.db.ListOrphanedBoards(ctx, page.After, limit+1)
	if err != nil {
		return BoardsPage{}, fmt.Errorf("list orphaned boards: %w", err)
	}

	rows, next := cut(rows, limit, func(row DatabaseBoard) Keyset { return Keyset{At: row.LastModifiedAt, ID: row.ID} })
	boards := make([]BoardSummary, 0, len(rows))
	for _, row := range rows {
		boards = append(boards, boardSummary(row))
	}
	return BoardsPage{Boards: boards, NextCursor: next}, nil
}

func (s *service) GetBoard(ctx context.Context, id uuid.UUID) (BoardDetail, error) {
	board, err := s.getBoard(ctx, id)
	if err != nil {
		return BoardDetail{}, err
	}
	counts, err := s.db.GetBoardCounts(ctx, id)
	if err != nil {
		return BoardDetail{}, fmt.Errorf("get board counts: %w", err)
	}
	return BoardDetail{BoardSummary: boardSummary(board), Counts: counts}, nil
}

func (s *service) ListParticipants(ctx context.Context, boardID uuid.UUID, page PageRequest) (ParticipantsPage, error) {
	if _, err := s.getBoard(ctx, boardID); err != nil {
		return ParticipantsPage{}, err
	}
	limit := limitOf(page, DefaultParticipantsLimit)
	rows, err := s.db.ListParticipants(ctx, boardID, page.After, limit+1)
	if err != nil {
		return ParticipantsPage{}, fmt.Errorf("list participants: %w", err)
	}

	rows, next := cut(rows, limit, func(row DatabaseParticipant) Keyset {
		return Keyset{Rank: roleRank(row.Role), At: row.JoinedAt, ID: row.UserID}
	})
	participants := make([]Participant, 0, len(rows))
	for _, row := range rows {
		participants = append(participants, Participant{
			ID:          row.UserID,
			Name:        row.Name,
			Role:        row.Role,
			AccountType: row.AccountType,
			Banned:      row.Banned,
			JoinedAt:    row.JoinedAt,
		})
	}
	return ParticipantsPage{Participants: participants, NextCursor: next}, nil
}

// roleRank orders the roles of participants: OWNER, MODERATOR, PARTICIPANT.
func roleRank(r role.Role) int {
	switch r {
	case role.OwnerRole:
		return 0
	case role.ModeratorRole:
		return 1
	}
	return 2
}

func limitOf(page PageRequest, fallback int) int {
	if page.Limit < 1 {
		return fallback
	}
	return page.Limit
}

// cut keeps the first limit rows; if there were more, the cursor continues after the last kept row.
func cut[T any](rows []T, limit int, position func(T) Keyset) ([]T, *string) {
	if len(rows) <= limit {
		return rows, nil
	}
	rows = rows[:limit]
	cursor := EncodeCursor(position(rows[limit-1]))
	return rows, &cursor
}

func boardSummary(board DatabaseBoard) BoardSummary {
	summary := BoardSummary{
		ID:               board.ID,
		Name:             board.Name,
		CreatedAt:        board.CreatedAt,
		LastModifiedAt:   board.LastModifiedAt,
		AccessPolicy:     board.AccessPolicy,
		ParticipantCount: board.ParticipantCount,
	}
	if board.OwnerID != nil {
		owner := UserRef{ID: *board.OwnerID}
		if board.OwnerName != nil {
			owner.Name = *board.OwnerName
		}
		if board.OwnerAccountType != nil {
			owner.AccountType = *board.OwnerAccountType
		}
		summary.Owner = &owner
	}
	return summary
}
