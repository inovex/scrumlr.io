// Package dataprotection lets instance admins delete users and boards and hand orphaned boards over to a new owner.
// Every change runs in one transaction together with its audit log entry and is answered with a receipt.
package dataprotection

import (
	"errors"
	"fmt"
	"time"

	"uuid"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// Mode of a user deletion. Only DELETE is supported, ANONYMIZE is reserved.
type Mode string

const (
	ModeDelete    Mode = "DELETE"
	ModeAnonymize Mode = "ANONYMIZE"
)

// BoardAction is the decision for a board whose only owner is deleted.
type BoardAction string

const (
	ActionDeleteBoard BoardAction = "DELETE_BOARD"
	ActionTransfer    BoardAction = "TRANSFER"
)

// Keys of the backup notice shown with every receipt.
const (
	BackupNoticeGeneral  = "Admin.UsersData.backupNotice.general"
	BackupNoticeWithDays = "Admin.UsersData.backupNotice.withDays"
)

// MaxBodyBytes is the size limit of request bodies.
const MaxBodyBytes = 16 * 1024

// MaxUserDeletionBodyBytes is the size limit of the body of a user deletion, which has a decision for every board
// the user owns alone.
const MaxUserDeletionBodyBytes = 1024 * 1024

// Machine readable error codes.
const (
	CodeInvalidID             = "INVALID_ID"
	CodeInvalidRequest        = "INVALID_REQUEST"
	CodeInvalidReason         = "INVALID_REASON"
	CodeInvalidTicketRef      = "INVALID_TICKET_REF"
	CodeUserNotFound          = "USER_NOT_FOUND"
	CodeBoardNotFound         = "BOARD_NOT_FOUND"
	CodeDeletionPlanOutdated  = "DELETION_PLAN_OUTDATED"
	CodeUserAlreadyDeleted    = "USER_ALREADY_DELETED"
	CodeBoardAlreadyDeleted   = "BOARD_ALREADY_DELETED"
	CodeSelfDeletion          = "SELF_DELETION"
	CodeUserIsAdmin           = "USER_IS_ADMIN"
	CodeBoardDecisionMissing  = "BOARD_DECISION_MISSING"
	CodeInvalidNewOwner       = "INVALID_NEW_OWNER"
	CodeNotAParticipant       = "NOT_A_PARTICIPANT"
	CodeAlreadyOwner          = "ALREADY_OWNER"
	CodePreviousOwnerRequired = "PREVIOUS_OWNER_REQUIRED"
	CodeModeNotSupported      = "MODE_NOT_SUPPORTED"
)

var (
	ErrUserNotFound          = errors.New("user not found")
	ErrBoardNotFound         = errors.New("board not found")
	ErrSelfDeletion          = errors.New("admins cannot delete their own account in the administration")
	ErrUserIsAdmin           = errors.New("admins cannot be deleted, revoke the admin role first")
	ErrBoardDecisionMissing  = errors.New("every board without another owner needs exactly one decision")
	ErrInvalidNewOwner       = errors.New("the new owner is no candidate of the board")
	ErrNotAParticipant       = errors.New("the new owner has no session on the board or is banned")
	ErrAlreadyOwner          = errors.New("the user already owns the board")
	ErrPreviousOwnerRequired = errors.New("tell what happens to the previous owner")
	ErrModeNotSupported      = errors.New("only DELETE is supported")
)

// PlanOutdatedError is returned when the plan of a deletion changed since its preview.
type PlanOutdatedError struct {
	CurrentPlan DeletionPlan
}

func (e *PlanOutdatedError) Error() string { return "the deletion plan is outdated" }

// UserAlreadyDeletedError carries the receipt of the earlier deletion of the user.
type UserAlreadyDeletedError struct {
	Receipt DeletionReceipt
}

func (e *UserAlreadyDeletedError) Error() string {
	return fmt.Sprintf("user %s was already deleted", e.Receipt.UserID)
}

// BoardAlreadyDeletedError carries the receipt of the earlier deletion of the board.
type BoardAlreadyDeletedError struct {
	Receipt BoardDeletionReceipt
}

func (e *BoardAlreadyDeletedError) Error() string {
	return fmt.Sprintf("board %s was already deleted", e.Receipt.BoardID)
}

// PlanCounts are the numbers of objects deleted with a user.
type PlanCounts struct {
	Notes                   int `json:"notes"`
	Votes                   int `json:"votes"`
	Reactions               int `json:"reactions"`
	Templates               int `json:"templates"`
	Boards                  int `json:"boards"`
	ForeignVotesOnNotes     int `json:"foreignVotesOnNotes"`
	ForeignReactionsOnNotes int `json:"foreignReactionsOnNotes"`
}

// Candidate is a participant who can take over a board.
type Candidate struct {
	ID          uuid.UUID          `json:"id"`
	Name        string             `json:"name"`
	Role        role.Role          `json:"role"`
	AccountType common.AccountType `json:"accountType"`
}

// SoleOwnerBoard is a board the user owns alone.
type SoleOwnerBoard struct {
	ID               uuid.UUID `json:"id"`
	Name             *string   `json:"name"`
	ParticipantCount int       `json:"participantCount"`
	// Candidates are moderators first, then participants, each by joinedAt; banned users are left out.
	Candidates []Candidate `json:"candidates"`
}

// DeletionPlan is the preview of a user deletion.
type DeletionPlan struct {
	PlanVersion     string                `json:"planVersion"`
	Counts          PlanCounts            `json:"counts"`
	SoleOwnerBoards []SoleOwnerBoard      `json:"soleOwnerBoards"`
	BackupNotice    auditlog.BackupNotice `json:"backupNotice"`
}

// BoardDecision tells what happens to a board without another owner.
type BoardDecision struct {
	ID       uuid.UUID   `json:"id"`
	Action   BoardAction `json:"action"`
	NewOwner *uuid.UUID  `json:"newOwner,omitempty"`
}

// UserDeletion is the validated body of DELETE /admin/users/{id}.
type UserDeletion struct {
	PlanVersion string
	Boards      []BoardDecision
	ReasonCode  string
	TicketRef   *string
}

// BoardDeletion is the validated body of DELETE /admin/boards/{id}.
type BoardDeletion struct {
	ReasonCode string
	TicketRef  *string
}

// OwnerTransfer is the validated body of PUT /admin/boards/{id}/owner.
type OwnerTransfer struct {
	UserID        uuid.UUID
	PreviousOwner *auditlog.PreviousOwnerAction
	TicketRef     *string
}

// DeletionReceipt is the receipt of a deleted user with the id of its audit log entry.
type DeletionReceipt struct {
	AuditID uuid.UUID `json:"auditId"`
	auditlog.DeletionReceipt
}

// BoardDeletionReceipt is the receipt of a deleted board with the id of its audit log entry.
type BoardDeletionReceipt struct {
	AuditID uuid.UUID `json:"auditId"`
	auditlog.BoardDeletionReceipt
}

// User is a user as read for a deletion.
type User struct {
	ID               uuid.UUID
	Name             string
	AccountType      common.AccountType
	InstanceRole     users.InstanceRole
	OIDCProviderID   *uuid.UUID
	OIDCProviderSlug *string
}

// Participant is a session on a board.
type Participant struct {
	UserID      uuid.UUID
	Name        string
	Role        role.Role
	AccountType common.AccountType
	Banned      bool
	JoinedAt    time.Time
}

// OwnedBoard is a board the user owns alone, with all other sessions (banned ones included).
type OwnedBoard struct {
	ID               uuid.UUID
	Name             *string
	ParticipantCount int
	Participants     []Participant
}

// Board is a board as read for a deletion or transfer.
type Board struct {
	ID   uuid.UUID
	Name *string
}
