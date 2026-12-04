package adminlookup

import (
	"context"

	"uuid"

	"scrumlr.io/server/auditlog"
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

func (s *service) SearchUsers(context.Context, uuid.UUID, SearchQuery) (SearchResult, error) {
	return SearchResult{}, errNotImplemented
}

func (s *service) GetUser(context.Context, uuid.UUID, uuid.UUID) (UserDetail, error) {
	return UserDetail{}, errNotImplemented
}

func (s *service) ListUserBoards(context.Context, uuid.UUID, PageRequest) (UserBoardsPage, error) {
	return UserBoardsPage{}, errNotImplemented
}

func (s *service) FindBoard(context.Context, uuid.UUID) (BoardMatches, error) {
	return BoardMatches{}, errNotImplemented
}

func (s *service) ListOrphanedBoards(context.Context, PageRequest) (BoardsPage, error) {
	return BoardsPage{}, errNotImplemented
}

func (s *service) GetBoard(context.Context, uuid.UUID) (BoardDetail, error) {
	return BoardDetail{}, errNotImplemented
}

func (s *service) ListParticipants(context.Context, uuid.UUID, PageRequest) (ParticipantsPage, error) {
	return ParticipantsPage{}, errNotImplemented
}
