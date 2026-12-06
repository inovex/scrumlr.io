package dataprotection

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"uuid"

	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/role"
	"scrumlr.io/server/timeprovider"
)

// Revoker revokes the sessions of a deleted user on all replicas (revocation.Publisher).
type Revoker interface {
	Revoke(ctx context.Context, userID uuid.UUID) error
}

// BoardKeyForgetter drops the cached content key of a deleted board (*contentkeys.Service).
type BoardKeyForgetter interface {
	ForgetBoard(boardID uuid.UUID)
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
	keys                BoardKeyForgetter
}

// NewService returns the Service. backupRetentionDays is the configured backup rotation; nil shows a general notice.
// keys drops the cached content keys of deleted boards.
func NewService(db Database, audit auditlog.Writer, notifier Notifier, revoker Revoker, clock timeprovider.TimeProvider, backupRetentionDays *int, keys BoardKeyForgetter) Service {
	return &service{db: db, audit: audit, notifier: notifier, revoker: revoker, clock: clock, backupRetentionDays: backupRetentionDays, keys: keys}
}

// errGone ends a transaction whose user or board does not exist (anymore); the caller then looks for the audit
// entry of an earlier deletion.
var errGone = errors.New("the target does not exist")

// runInTx runs fn in a transaction and runs it once more if the transaction failed because of a deadlock or a
// serialization failure.
func (s *service) runInTx(ctx context.Context, fn func(ctx context.Context, tx TxDatabase) error) error {
	err := s.db.RunInTx(ctx, fn)
	if errors.Is(err, ErrTxConflict) {
		logger.FromContext(ctx).Infow("transaction conflicted with another one, running it again", "err", err)
		err = s.db.RunInTx(ctx, fn)
	}
	return err
}

func (s *service) PreviewUserDeletion(ctx context.Context, actor, userID uuid.UUID) (DeletionPlan, error) {
	if actor == userID {
		return DeletionPlan{}, ErrSelfDeletion
	}

	var plan DeletionPlan
	err := s.runInTx(ctx, func(ctx context.Context, tx TxDatabase) error {
		user, err := tx.GetUser(ctx, userID)
		if errors.Is(err, sql.ErrNoRows) {
			return errGone
		}
		if err != nil {
			return fmt.Errorf("unable to read user: %w", err)
		}
		if isAdmin(user) {
			return ErrUserIsAdmin
		}
		plan, err = s.plan(ctx, tx, userID, false)
		return err
	})
	if errors.Is(err, errGone) {
		return DeletionPlan{}, s.userGone(ctx, userID)
	}
	if err != nil {
		return DeletionPlan{}, err
	}
	return plan, nil
}

// plan reads the current plan of deleting the user. lock locks the boards the user owns alone first, so they
// cannot be handed over meanwhile.
func (s *service) plan(ctx context.Context, tx TxDatabase, userID uuid.UUID, lock bool) (DeletionPlan, error) {
	if lock {
		if err := tx.LockSoleOwnedBoards(ctx, userID); err != nil {
			return DeletionPlan{}, fmt.Errorf("unable to lock the boards owned by the user: %w", err)
		}
	}
	owned, err := tx.SoleOwnedBoards(ctx, userID)
	if err != nil {
		return DeletionPlan{}, fmt.Errorf("unable to read the boards owned by the user: %w", err)
	}
	counts, err := tx.CountUserData(ctx, userID)
	if err != nil {
		return DeletionPlan{}, fmt.Errorf("unable to count the data of the user: %w", err)
	}
	return newPlan(userID, owned, counts, NewBackupNotice(s.backupRetentionDays)), nil
}

// userDeletion is what a committed user deletion changed, for the events after the commit.
type userDeletion struct {
	receipt      DeletionReceipt
	deleted      []uuid.UUID
	remaining    []uuid.UUID
	deletedBoard map[uuid.UUID]bool
	// released are the boards whose shared note was a note of the user
	released map[uuid.UUID]bool
}

func (s *service) DeleteUser(ctx context.Context, actor, userID uuid.UUID, request UserDeletion) (DeletionReceipt, error) {
	if actor == userID {
		return DeletionReceipt{}, ErrSelfDeletion
	}

	var result userDeletion
	err := s.runInTx(ctx, func(ctx context.Context, tx TxDatabase) error {
		var err error
		result, err = s.deleteUserInTx(ctx, tx, actor, userID, request)
		return err
	})
	if errors.Is(err, errGone) {
		return DeletionReceipt{}, s.userGone(ctx, userID)
	}
	if errors.Is(err, ErrLockTimeout) {
		return DeletionReceipt{}, s.planAfterLockTimeout(ctx, userID, err)
	}
	if err != nil {
		return DeletionReceipt{}, err
	}

	s.afterUserDeletion(ctx, userID, result)
	return result.receipt, nil
}

// planAfterLockTimeout answers a deletion that waited too long for a lock with the current plan, so the admin can
// look at it and try again; if it cannot be read, the timeout is returned.
func (s *service) planAfterLockTimeout(ctx context.Context, userID uuid.UUID, timeout error) error {
	var plan DeletionPlan
	err := s.runInTx(ctx, func(ctx context.Context, tx TxDatabase) error {
		if _, err := tx.GetUser(ctx, userID); errors.Is(err, sql.ErrNoRows) {
			return errGone
		} else if err != nil {
			return err
		}
		var err error
		plan, err = s.plan(ctx, tx, userID, false)
		return err
	})
	if errors.Is(err, errGone) {
		return s.userGone(ctx, userID)
	}
	if err != nil {
		logger.FromContext(ctx).Errorw("unable to read the plan after a lock timeout", "user", userID, "err", err)
		return timeout
	}
	return &PlanOutdatedError{CurrentPlan: plan}
}

func (s *service) deleteUserInTx(ctx context.Context, tx TxDatabase, actor, userID uuid.UUID, request UserDeletion) (userDeletion, error) {
	if err := tx.LockDeletions(ctx); err != nil {
		return userDeletion{}, fmt.Errorf("unable to wait for other deletions: %w", err)
	}
	user, err := tx.LockUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return userDeletion{}, errGone
	}
	if err != nil {
		return userDeletion{}, fmt.Errorf("unable to lock user: %w", err)
	}
	if isAdmin(user) {
		return userDeletion{}, ErrUserIsAdmin
	}

	plan, err := s.plan(ctx, tx, userID, true)
	if err != nil {
		return userDeletion{}, err
	}
	if plan.PlanVersion != request.PlanVersion {
		return userDeletion{}, &PlanOutdatedError{CurrentPlan: plan}
	}
	if err := validateDecisions(plan, request.Boards); err != nil {
		return userDeletion{}, err
	}

	label, err := s.actorLabel(ctx, tx, actor)
	if err != nil {
		return userDeletion{}, err
	}
	members, err := tx.MemberBoards(ctx, userID)
	if err != nil {
		return userDeletion{}, fmt.Errorf("unable to read the boards of the user: %w", err)
	}

	deletedAt := s.clock.Now().UTC()
	notice := NewBackupNotice(s.backupRetentionDays)
	result := userDeletion{deleted: []uuid.UUID{}, deletedBoard: map[uuid.UUID]bool{}}
	transferred := []auditlog.BoardTransfer{}

	for _, decision := range request.Boards {
		switch decision.Action {
		case ActionDeleteBoard:
			if _, err := s.deleteBoardInTx(ctx, tx, actor, label, decision.ID, request.ReasonCode, request.TicketRef, deletedAt, &userID); err != nil {
				return userDeletion{}, err
			}
			result.deleted = append(result.deleted, decision.ID)
			result.deletedBoard[decision.ID] = true
		case ActionTransfer:
			// the new owner must not be deleted meanwhile; if that just happened, the plan changed
			if err := tx.LockUserKey(ctx, *decision.NewOwner); errors.Is(err, sql.ErrNoRows) {
				current, err := s.plan(ctx, tx, userID, false)
				if err != nil {
					return userDeletion{}, err
				}
				return userDeletion{}, &PlanOutdatedError{CurrentPlan: current}
			} else if err != nil {
				return userDeletion{}, fmt.Errorf("unable to lock the new owner: %w", err)
			}
			if err := tx.SetRole(ctx, decision.ID, *decision.NewOwner, role.OwnerRole); err != nil {
				return userDeletion{}, fmt.Errorf("unable to hand the board over: %w", err)
			}
			// the deleted user leaves the board completely; the session goes with the user
			previous := auditlog.PreviousOwnerRemove
			entry := auditlog.BoardOwnerTransferred(actor, decision.ID, auditlog.BoardOwnerTransferredDetails{
				NewOwnerID:      *decision.NewOwner,
				PreviousOwnerID: &userID,
				PreviousOwner:   &previous,
				CausedByUser:    &userID,
			}, request.TicketRef)
			if _, err := s.audit.WriteTx(ctx, tx.IDB(), entry); err != nil {
				return userDeletion{}, err
			}
			transferred = append(transferred, auditlog.BoardTransfer{ID: decision.ID, NewOwner: *decision.NewOwner})
		default:
			return userDeletion{}, ErrBoardDecisionMissing
		}
	}

	released, err := tx.ReleaseSharedNotes(ctx, userID)
	if err != nil {
		return userDeletion{}, fmt.Errorf("unable to release the shared notes of the user: %w", err)
	}
	result.released = map[uuid.UUID]bool{}
	for _, board := range released {
		result.released[board] = true
	}
	if err := tx.ReparentForeignStackChildren(ctx, userID); err != nil {
		return userDeletion{}, fmt.Errorf("unable to hand over the stacks of the user: %w", err)
	}
	if err := tx.DeleteNotes(ctx, userID); err != nil {
		return userDeletion{}, fmt.Errorf("unable to delete the notes of the user: %w", err)
	}
	if err := tx.DeleteUser(ctx, userID); err != nil {
		return userDeletion{}, fmt.Errorf("unable to delete the user: %w", err)
	}

	result.remaining = []uuid.UUID{}
	for _, board := range members {
		if !result.deletedBoard[board] {
			result.remaining = append(result.remaining, board)
		}
	}

	receipt := auditlog.DeletionReceipt{
		UserID:       userID,
		AccountType:  string(user.AccountType),
		ProviderName: providerName(user),
		DeletedAt:    deletedAt,
		ActorLabel:   label,
		ReasonCode:   request.ReasonCode,
		TicketRef:    request.TicketRef,
		Counts: auditlog.DeletionCounts{
			Notes:                   plan.Counts.Notes,
			Votes:                   plan.Counts.Votes,
			Reactions:               plan.Counts.Reactions,
			Templates:               plan.Counts.Templates,
			ForeignVotesOnNotes:     plan.Counts.ForeignVotesOnNotes,
			ForeignReactionsOnNotes: plan.Counts.ForeignReactionsOnNotes,
		},
		BoardsDeleted:     result.deleted,
		BoardsTransferred: transferred,
		BoardsLeft:        len(result.remaining),
		BackupNotice:      notice,
	}
	auditID, err := s.audit.WriteTx(ctx, tx.IDB(), auditlog.UserDeleted(actor, label, userID, request.ReasonCode, request.TicketRef, receipt))
	if err != nil {
		return userDeletion{}, err
	}
	result.receipt = DeletionReceipt{AuditID: auditID, DeletionReceipt: receipt}
	return result, nil
}

// validateDecisions checks that every board of the plan has exactly one decision, that there are no decisions for
// other boards and that every transfer goes to a candidate of its board.
func validateDecisions(plan DeletionPlan, decisions []BoardDecision) error {
	boards := map[uuid.UUID]SoleOwnerBoard{}
	for _, board := range plan.SoleOwnerBoards {
		boards[board.ID] = board
	}
	if len(decisions) != len(boards) {
		return ErrBoardDecisionMissing
	}
	decided := map[uuid.UUID]bool{}
	for _, decision := range decisions {
		if _, planned := boards[decision.ID]; !planned || decided[decision.ID] {
			return ErrBoardDecisionMissing
		}
		decided[decision.ID] = true
	}
	for _, decision := range decisions {
		switch decision.Action {
		case ActionDeleteBoard:
		case ActionTransfer:
			if decision.NewOwner == nil {
				return ErrInvalidNewOwner
			}
			isCandidate := slices.ContainsFunc(boards[decision.ID].Candidates, func(c Candidate) bool { return c.ID == *decision.NewOwner })
			if !isCandidate {
				return ErrInvalidNewOwner
			}
		default:
			return ErrBoardDecisionMissing
		}
	}
	return nil
}

// afterUserDeletion tells the boards about the deletion and revokes the sessions of the user. Failures are logged
// only: the deletion is committed.
func (s *service) afterUserDeletion(ctx context.Context, userID uuid.UUID, result userDeletion) {
	for _, board := range result.deleted {
		s.forgetBoardKey(board)
	}
	ctx = context.WithoutCancel(ctx)
	log := logger.FromContext(ctx)
	for _, board := range result.deleted {
		if err := s.notifier.BoardDeleted(ctx, board); err != nil {
			log.Errorw("unable to announce the deletion of a board", "board", board, "err", err)
		}
	}
	for _, board := range result.remaining {
		if result.released[board] {
			if err := s.notifier.BoardUpdated(ctx, board); err != nil {
				log.Errorw("unable to update a board after releasing its shared note", "board", board, "err", err)
			}
		}
		if err := s.notifier.BoardContentsChanged(ctx, board); err != nil {
			log.Errorw("unable to update a board after deleting a participant", "board", board, "err", err)
		}
	}
	if s.revoker == nil {
		return
	}
	if err := s.revoker.Revoke(ctx, userID); err != nil {
		log.Errorw("unable to revoke the sessions of a deleted user", "user", userID, "err", err)
	}
}

func (s *service) DeleteBoard(ctx context.Context, actor, boardID uuid.UUID, request BoardDeletion) (BoardDeletionReceipt, error) {
	var receipt BoardDeletionReceipt
	err := s.runInTx(ctx, func(ctx context.Context, tx TxDatabase) error {
		if _, err := tx.LockBoard(ctx, boardID); errors.Is(err, sql.ErrNoRows) {
			return errGone
		} else if err != nil {
			return fmt.Errorf("unable to lock board: %w", err)
		}
		label, err := s.actorLabel(ctx, tx, actor)
		if err != nil {
			return err
		}
		receipt, err = s.deleteBoardInTx(ctx, tx, actor, label, boardID, request.ReasonCode, request.TicketRef, s.clock.Now().UTC(), nil)
		return err
	})
	if errors.Is(err, errGone) {
		return BoardDeletionReceipt{}, s.boardGone(ctx, boardID)
	}
	if err != nil {
		return BoardDeletionReceipt{}, err
	}

	s.forgetBoardKey(boardID)
	ctx = context.WithoutCancel(ctx)
	if err := s.notifier.BoardDeleted(ctx, boardID); err != nil {
		logger.FromContext(ctx).Errorw("unable to announce the deletion of a board", "board", boardID, "err", err)
	}
	return receipt, nil
}

// forgetBoardKey drops the cached content key of a board whose deletion is committed.
func (s *service) forgetBoardKey(boardID uuid.UUID) {
	if s.keys != nil {
		s.keys.ForgetBoard(boardID)
	}
}

// deleteBoardInTx counts and deletes a board and writes its audit entry. causedByUser is the deleted user whose
// board it was, nil for a deletion of the board alone.
func (s *service) deleteBoardInTx(ctx context.Context, tx TxDatabase, actor uuid.UUID, label string, boardID uuid.UUID, reasonCode string, ticketRef *string, deletedAt time.Time, causedByUser *uuid.UUID) (BoardDeletionReceipt, error) {
	counts, err := tx.CountBoardData(ctx, boardID)
	if err != nil {
		return BoardDeletionReceipt{}, fmt.Errorf("unable to count the data of the board: %w", err)
	}
	if err := tx.DeleteBoard(ctx, boardID); err != nil {
		return BoardDeletionReceipt{}, fmt.Errorf("unable to delete the board: %w", err)
	}
	receipt := auditlog.BoardDeletionReceipt{
		BoardID:      boardID,
		DeletedAt:    deletedAt,
		ActorLabel:   label,
		ReasonCode:   reasonCode,
		TicketRef:    ticketRef,
		Counts:       counts,
		BackupNotice: NewBackupNotice(s.backupRetentionDays),
	}
	auditID, err := s.audit.WriteTx(ctx, tx.IDB(), auditlog.BoardDeleted(actor, label, boardID, reasonCode, ticketRef, receipt, causedByUser))
	if err != nil {
		return BoardDeletionReceipt{}, err
	}
	return BoardDeletionReceipt{AuditID: auditID, BoardDeletionReceipt: receipt}, nil
}

func (s *service) TransferOwnership(ctx context.Context, actor, boardID uuid.UUID, request OwnerTransfer) (adminlookup.BoardSummary, error) {
	var summary adminlookup.BoardSummary
	err := s.runInTx(ctx, func(ctx context.Context, tx TxDatabase) error {
		if _, err := tx.LockBoard(ctx, boardID); errors.Is(err, sql.ErrNoRows) {
			return ErrBoardNotFound
		} else if err != nil {
			return fmt.Errorf("unable to lock board: %w", err)
		}

		target, err := tx.GetParticipant(ctx, boardID, request.UserID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotAParticipant
		}
		if err != nil {
			return fmt.Errorf("unable to read the new owner: %w", err)
		}
		if target.Banned {
			return ErrNotAParticipant
		}
		if target.Role == role.OwnerRole {
			return ErrAlreadyOwner
		}

		owners, err := tx.BoardOwners(ctx, boardID)
		if err != nil {
			return fmt.Errorf("unable to read the owners of the board: %w", err)
		}
		previousOwners := slices.DeleteFunc(slices.Clone(owners), func(id uuid.UUID) bool { return id == request.UserID })
		if len(previousOwners) > 0 && request.PreviousOwner == nil {
			return ErrPreviousOwnerRequired
		}

		// the new owner must not be deleted meanwhile
		if err := tx.LockUserKey(ctx, request.UserID); errors.Is(err, sql.ErrNoRows) {
			return ErrNotAParticipant
		} else if err != nil {
			return fmt.Errorf("unable to lock the new owner: %w", err)
		}
		if err := tx.SetRole(ctx, boardID, request.UserID, role.OwnerRole); err != nil {
			return fmt.Errorf("unable to hand the board over: %w", err)
		}
		details := auditlog.BoardOwnerTransferredDetails{NewOwnerID: request.UserID}
		for _, previous := range previousOwners {
			switch *request.PreviousOwner {
			case auditlog.PreviousOwnerDemoteToModerator:
				err = tx.SetRole(ctx, boardID, previous, role.ModeratorRole)
			case auditlog.PreviousOwnerRemove:
				err = tx.RemoveParticipant(ctx, boardID, previous)
			default:
				err = fmt.Errorf("unknown handling of the previous owner %q", *request.PreviousOwner)
			}
			if err != nil {
				return fmt.Errorf("unable to change the previous owner: %w", err)
			}
		}
		// the product allows one owner only; if a board ever had several, all of them are changed and the first by
		// joinedAt is recorded in the audit log
		if len(previousOwners) > 0 {
			previousOwner := previousOwners[0]
			handling := *request.PreviousOwner
			details.PreviousOwnerID = &previousOwner
			details.PreviousOwner = &handling
		}

		if _, err := s.audit.WriteTx(ctx, tx.IDB(), auditlog.BoardOwnerTransferred(actor, boardID, details, request.TicketRef)); err != nil {
			return err
		}
		summary, err = tx.GetBoardSummary(ctx, boardID)
		if err != nil {
			return fmt.Errorf("unable to read the board: %w", err)
		}
		return nil
	})
	if err != nil {
		return adminlookup.BoardSummary{}, err
	}

	ctx = context.WithoutCancel(ctx)
	if err := s.notifier.ParticipantsChanged(ctx, boardID); err != nil {
		logger.FromContext(ctx).Errorw("unable to update the participants of a board after a transfer", "board", boardID, "err", err)
	}
	return summary, nil
}

// actorLabel reads the name of the acting admin as stored with a deletion.
func (s *service) actorLabel(ctx context.Context, tx TxDatabase, actor uuid.UUID) (string, error) {
	admin, err := tx.GetUser(ctx, actor)
	if err != nil {
		return "", fmt.Errorf("unable to read the acting admin: %w", err)
	}
	return actorLabel(admin.Name), nil
}

// userGone answers a deletion or preview of a user that does not exist: 410 with the receipt of the earlier
// deletion if there is one in the audit log, 404 otherwise.
func (s *service) userGone(ctx context.Context, userID uuid.UUID) error {
	entry, err := s.db.FindAuditEntry(ctx, auditlog.ActionUserDeleted, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return fmt.Errorf("unable to look for an earlier deletion of the user: %w", err)
	}
	var details auditlog.UserDeletedDetails
	if err := json.Unmarshal(entry.Details, &details); err != nil {
		return fmt.Errorf("unable to read the receipt of an earlier deletion: %w", err)
	}
	return &UserAlreadyDeletedError{Receipt: DeletionReceipt{AuditID: entry.ID, DeletionReceipt: details.Receipt}}
}

// boardGone answers a deletion of a board that does not exist: 410 with the receipt of the earlier deletion if
// there is one in the audit log, 404 otherwise.
func (s *service) boardGone(ctx context.Context, boardID uuid.UUID) error {
	entry, err := s.db.FindAuditEntry(ctx, auditlog.ActionBoardDeleted, boardID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrBoardNotFound
	}
	if err != nil {
		return fmt.Errorf("unable to look for an earlier deletion of the board: %w", err)
	}
	var details auditlog.BoardDeletedDetails
	if err := json.Unmarshal(entry.Details, &details); err != nil {
		return fmt.Errorf("unable to read the receipt of an earlier deletion: %w", err)
	}
	return &BoardAlreadyDeletedError{Receipt: BoardDeletionReceipt{AuditID: entry.ID, BoardDeletionReceipt: details.Receipt}}
}
