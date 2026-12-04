package auditlog

import (
	"time"

	"uuid"
)

// BackupNotice tells admins how long deleted data remains in backups.
type BackupNotice struct {
	Key  string `json:"key"`
	Days *int   `json:"days"`
}

// DeletionCounts are the numbers of deleted objects of a user.
type DeletionCounts struct {
	Notes                   int `json:"notes"`
	Votes                   int `json:"votes"`
	Reactions               int `json:"reactions"`
	Templates               int `json:"templates"`
	ForeignVotesOnNotes     int `json:"foreignVotesOnNotes"`
	ForeignReactionsOnNotes int `json:"foreignReactionsOnNotes"`
}

// BoardTransfer is a board handed over to a new owner during the deletion of a user.
type BoardTransfer struct {
	ID       uuid.UUID `json:"id"`
	NewOwner uuid.UUID `json:"newOwner"`
}

// DeletionReceipt is the receipt of a deleted user as stored in the audit log. The id of the entry (auditId) is
// added when the receipt is read.
type DeletionReceipt struct {
	UserID            uuid.UUID       `json:"userId"`
	AccountType       string          `json:"accountType"`
	ProviderName      *string         `json:"providerName"`
	DeletedAt         time.Time       `json:"deletedAt"`
	ActorLabel        string          `json:"actorLabel"`
	ReasonCode        string          `json:"reasonCode"`
	TicketRef         *string         `json:"ticketRef"`
	Counts            DeletionCounts  `json:"counts"`
	BoardsDeleted     []uuid.UUID     `json:"boardsDeleted"`
	BoardsTransferred []BoardTransfer `json:"boardsTransferred"`
	BoardsLeft        int             `json:"boardsLeft"`
	BackupNotice      BackupNotice    `json:"backupNotice"`
}

// UserDeletedDetails are the details of user.deleted.
type UserDeletedDetails struct {
	Receipt DeletionReceipt `json:"receipt"`
}

func (UserDeletedDetails) allowedFor(action Action) bool { return action == ActionUserDeleted }

// BoardDeletionCounts are the numbers of deleted objects of a board.
type BoardDeletionCounts struct {
	Notes        int `json:"notes"`
	Participants int `json:"participants"`
}

// BoardDeletionReceipt is the receipt of a deleted board as stored in the audit log, without auditId.
type BoardDeletionReceipt struct {
	BoardID      uuid.UUID           `json:"boardId"`
	DeletedAt    time.Time           `json:"deletedAt"`
	ActorLabel   string              `json:"actorLabel"`
	ReasonCode   string              `json:"reasonCode"`
	TicketRef    *string             `json:"ticketRef"`
	Counts       BoardDeletionCounts `json:"counts"`
	BackupNotice BackupNotice        `json:"backupNotice"`
}

// BoardDeletedDetails are the details of board.deleted. CausedByUser is set if the board was deleted together
// with its last owner.
type BoardDeletedDetails struct {
	Receipt      BoardDeletionReceipt `json:"receipt"`
	CausedByUser *uuid.UUID           `json:"causedByUser"`
}

func (BoardDeletedDetails) allowedFor(action Action) bool { return action == ActionBoardDeleted }

// PreviousOwnerAction tells what happened to the previous owner of a transferred board.
type PreviousOwnerAction string

const (
	PreviousOwnerDemoteToModerator PreviousOwnerAction = "DEMOTE_TO_MODERATOR"
	PreviousOwnerRemove            PreviousOwnerAction = "REMOVE"
)

// BoardOwnerTransferredDetails are the details of board.owner_transferred.
type BoardOwnerTransferredDetails struct {
	NewOwnerID      uuid.UUID            `json:"newOwnerId"`
	PreviousOwnerID *uuid.UUID           `json:"previousOwnerId"`
	PreviousOwner   *PreviousOwnerAction `json:"previousOwner"`
	CausedByUser    *uuid.UUID           `json:"causedByUser"`
}

func (BoardOwnerTransferredDetails) allowedFor(action Action) bool {
	return action == ActionBoardOwnerTransferred
}

func (d BoardOwnerTransferredDetails) validate() error {
	if d.PreviousOwner != nil && *d.PreviousOwner != PreviousOwnerDemoteToModerator && *d.PreviousOwner != PreviousOwnerRemove {
		return invalid("unknown handling of the previous owner %q", *d.PreviousOwner)
	}
	return nil
}

// UserDeleted records the deletion of a user. actorLabel is the name of the admin at that time; the receipt is
// stored without auditId, which is added when it is read.
func UserDeleted(actor uuid.UUID, actorLabel string, userID uuid.UUID, reasonCode string, ticketRef *string, receipt DeletionReceipt) Entry {
	if receipt.BoardsDeleted == nil {
		receipt.BoardsDeleted = []uuid.UUID{}
	}
	if receipt.BoardsTransferred == nil {
		receipt.BoardsTransferred = []BoardTransfer{}
	}
	return Entry{
		Action:     ActionUserDeleted,
		Actor:      Actor{Type: ActorTypeAdmin, ID: &actor, Label: &actorLabel},
		Target:     &Target{Type: TargetTypeUser, ID: userID.String()},
		Outcome:    OutcomeSuccess,
		ReasonCode: &reasonCode,
		TicketRef:  ticketRef,
		Details:    UserDeletedDetails{Receipt: receipt},
	}
}

// BoardDeleted records the deletion of a board. causedByUser is the deleted user whose last owned board it was.
func BoardDeleted(actor uuid.UUID, actorLabel string, boardID uuid.UUID, reasonCode string, ticketRef *string, receipt BoardDeletionReceipt, causedByUser *uuid.UUID) Entry {
	return Entry{
		Action:     ActionBoardDeleted,
		Actor:      Actor{Type: ActorTypeAdmin, ID: &actor, Label: &actorLabel},
		Target:     &Target{Type: TargetTypeBoard, ID: boardID.String()},
		Outcome:    OutcomeSuccess,
		ReasonCode: &reasonCode,
		TicketRef:  ticketRef,
		Details:    BoardDeletedDetails{Receipt: receipt, CausedByUser: causedByUser},
	}
}

// BoardOwnerTransferred records handing a board over to a new owner, optionally with the ticket of the request.
func BoardOwnerTransferred(actor uuid.UUID, boardID uuid.UUID, details BoardOwnerTransferredDetails, ticketRef *string) Entry {
	return Entry{
		Action:    ActionBoardOwnerTransferred,
		Actor:     AdminActor(actor),
		Target:    &Target{Type: TargetTypeBoard, ID: boardID.String()},
		Outcome:   OutcomeSuccess,
		TicketRef: ticketRef,
		Details:   details,
	}
}
