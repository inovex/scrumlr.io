package dataprotection

import (
	"context"

	"uuid"

	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/timeprovider"
)

// Revoker revokes the sessions of a deleted user on all replicas (revocation.Publisher).
type Revoker interface {
	Revoke(ctx context.Context, userID uuid.UUID) error
}

// Service deletes users and boards and transfers boards for admins.
type Service interface {
	// PreviewUserDeletion returns the plan of deleting the user.
	PreviewUserDeletion(ctx context.Context, actor, userID uuid.UUID) (DeletionPlan, error)
	// DeleteUser deletes the user with the decisions for its boards in one transaction and returns the receipt.
	DeleteUser(ctx context.Context, actor, userID uuid.UUID, request UserDeletion) (DeletionReceipt, error)
	// DeleteBoard deletes a board in one transaction and returns the receipt.
	DeleteBoard(ctx context.Context, actor, boardID uuid.UUID, request BoardDeletion) (BoardDeletionReceipt, error)
	// TransferOwnership hands a board over to one of its participants and returns the board.
	TransferOwnership(ctx context.Context, actor, boardID uuid.UUID, request OwnerTransfer) (adminlookup.BoardSummary, error)
}

type service struct {
	db                  Database
	audit               auditlog.Writer
	notifier            Notifier
	revoker             Revoker
	clock               timeprovider.TimeProvider
	backupRetentionDays *int
}

// NewService returns the Service. backupRetentionDays is the configured backup rotation; nil shows a general notice.
func NewService(db Database, audit auditlog.Writer, notifier Notifier, revoker Revoker, clock timeprovider.TimeProvider, backupRetentionDays *int) Service {
	return &service{db: db, audit: audit, notifier: notifier, revoker: revoker, clock: clock, backupRetentionDays: backupRetentionDays}
}

func (s *service) PreviewUserDeletion(ctx context.Context, actor, userID uuid.UUID) (DeletionPlan, error) {
	return DeletionPlan{}, errNotImplemented
}

func (s *service) DeleteUser(ctx context.Context, actor, userID uuid.UUID, request UserDeletion) (DeletionReceipt, error) {
	return DeletionReceipt{}, errNotImplemented
}

func (s *service) DeleteBoard(ctx context.Context, actor, boardID uuid.UUID, request BoardDeletion) (BoardDeletionReceipt, error) {
	return BoardDeletionReceipt{}, errNotImplemented
}

func (s *service) TransferOwnership(ctx context.Context, actor, boardID uuid.UUID, request OwnerTransfer) (adminlookup.BoardSummary, error) {
	return adminlookup.BoardSummary{}, errNotImplemented
}
