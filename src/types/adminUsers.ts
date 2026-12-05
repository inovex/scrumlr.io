// Types of finding, showing, exporting and deleting users in the administration
// (`/admin/users`, `/admin/users/{id}`, `/admin/users/{id}/boards`, `/admin/users/{id}/export`, deletion).
import {AuditBackupNotice, AuditReasonCode} from "./adminAudit";

/** Why a user was found by a search. */
export type UserMatchedBy = "id" | "name" | "providerSubject" | "board";

export type InstanceRole = "USER" | "ADMIN";

export type BoardRole = "OWNER" | "MODERATOR" | "PARTICIPANT";

/** A user found by `GET /admin/users`; without avatar and provider subject. */
export type UserSearchHit = {
  id: string;
  name: string;
  accountType: string;
  // slug of the OIDC provider or the lower case account type (e.g. `google`); `null` for guests
  providerName: string | null;
  createdAt: string;
  boardCount: number;
  instanceRole: InstanceRole;
  matchedBy: UserMatchedBy;
};

/** Body of `GET /admin/users`. */
export type UserSearchResult = {
  users: UserSearchHit[];
  // set when the searched id or link belongs to a board
  boardMatch: {id: string; name: string | null} | null;
  // more than the shown hits exist
  truncated: boolean;
};

/** A sign-in identity of a user; the subject is masked to its last four characters (`…a1f3`). */
export type UserIdentity = {providerType: string; providerName: string | null; subjectHint: string};

export type UserCounts = {notes: number; votes: number; reactions: number; templates: number; soleOwnerBoards: number};

/** Body of `GET /admin/users/{id}`. */
export type AdminUserDetail = {
  id: string;
  name: string;
  accountType: string;
  instanceRole: InstanceRole;
  boardCount: number;
  createdAt: string;
  // the requesting administrator
  current: boolean;
  identities: UserIdentity[];
  counts: UserCounts;
};

/** A board a user has a session on. */
export type UserBoard = {
  id: string;
  name: string | null;
  role: BoardRole;
  joinedAt: string;
  // the user is OWNER and no other OWNER exists
  soleOwner: boolean;
  participantCount: number;
};

/** Body of `GET /admin/users/{id}/boards`; `nextCursor` is `null` on the last page. */
export type UserBoardsPage = {boards: UserBoard[]; nextCursor: string | null};

export type PageRequest = {cursor?: string; limit?: number};

/** A downloaded export: the file and the name given by the server. */
export type UserExport = {blob: Blob; fileName: string};

export type BackupNotice = AuditBackupNotice;

/** Reason of a deletion of a user; `ABANDONED` exists for boards only. */
export type UserDeletionReasonCode = Exclude<AuditReasonCode, "ABANDONED">;

export type DeletionCandidate = {id: string; name: string; role: "MODERATOR" | "PARTICIPANT"; accountType: string};

export type SoleOwnerBoard = {
  id: string;
  name: string | null;
  participantCount: number;
  // moderators first, then by joining; banned people are left out; empty: the board can only be deleted
  candidates: DeletionCandidate[];
};

/** Body of `POST /admin/users/{id}/deletion-preview` and `currentPlan` of a 409. */
export type DeletionPlan = {
  planVersion: string;
  counts: {notes: number; votes: number; reactions: number; templates: number; boards: number; foreignVotesOnNotes: number; foreignReactionsOnNotes: number};
  soleOwnerBoards: SoleOwnerBoard[];
  backupNotice: BackupNotice;
};

export type BoardDecision = {id: string; action: "DELETE_BOARD"} | {id: string; action: "TRANSFER"; newOwner: string};

/** Body of `DELETE /admin/users/{id}` without the mode, which is always `DELETE`. */
export type UserDeletionRequest = {
  planVersion: string;
  boards: BoardDecision[];
  reasonCode: UserDeletionReasonCode;
  ticketRef?: string;
};

/** Body of `DELETE /admin/users/{id}` and `receipt` of a 410. */
export type DeletionReceipt = {
  auditId: string;
  userId: string;
  accountType: string;
  providerName: string | null;
  deletedAt: string;
  actorLabel: string;
  reasonCode: AuditReasonCode;
  ticketRef: string | null;
  counts: {notes: number; votes: number; reactions: number; templates: number; foreignVotesOnNotes: number; foreignReactionsOnNotes: number};
  boardsDeleted: string[];
  boardsTransferred: {id: string; newOwner: string}[];
  boardsLeft: number;
  backupNotice: BackupNotice;
};

export type AdminUsersErrorCode =
  | "INVALID_ID"
  | "INVALID_QUERY"
  | "QUERY_TOO_SHORT"
  | "INVALID_FILTER"
  | "INVALID_CURSOR"
  | "INVALID_LIMIT"
  | "INVALID_REQUEST"
  | "INVALID_TICKET_REF"
  | "INVALID_REASON"
  | "USER_NOT_FOUND"
  | "DELETION_PLAN_OUTDATED"
  | "USER_ALREADY_DELETED"
  | "SELF_DELETION"
  | "USER_IS_ADMIN"
  | "BOARD_DECISION_MISSING"
  | "INVALID_NEW_OWNER"
  | "MODE_NOT_SUPPORTED";
