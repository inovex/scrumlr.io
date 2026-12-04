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

func (UserDeletedDetails) allowedFor(action Action) bool { return false }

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

func (BoardDeletedDetails) allowedFor(action Action) bool { return false }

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

func (BoardOwnerTransferredDetails) allowedFor(action Action) bool { return false }

// UserDeleted records the deletion of a user.
func UserDeleted(actor uuid.UUID, actorLabel string, userID uuid.UUID, reasonCode string, ticketRef *string, receipt DeletionReceipt) Entry {
	return Entry{}
}

// BoardDeleted records the deletion of a board.
func BoardDeleted(actor uuid.UUID, actorLabel string, boardID uuid.UUID, reasonCode string, ticketRef *string, receipt BoardDeletionReceipt, causedByUser *uuid.UUID) Entry {
	return Entry{}
}

// BoardOwnerTransferred records handing a board over to a new owner.
func BoardOwnerTransferred(actor uuid.UUID, boardID uuid.UUID, details BoardOwnerTransferredDetails, ticketRef *string) Entry {
	return Entry{}
}
