// Types of the audit log of the administration (`GET /admin/audit-log`, `GET /admin/audit-log/{id}`).

/** Actions written to the audit log; the server may add more, so unknown values must be shown as they are. */
export type AuditAction =
  | "settings.updated"
  | "provider.created"
  | "provider.deleted"
  | "provider.enabled"
  | "provider.disabled"
  | "template.created"
  | "template.updated"
  | "template.deleted"
  | "admin.granted"
  | "admin.revoked"
  | "user.searched"
  | "user.exported"
  | "user.deleted"
  | "board.deleted"
  | "board.owner_transferred"
  | "access.denied"
  | "encryption.mode_changed"
  | "encryption.migration_started"
  | "encryption.migration_finished"
  | "encryption.locked"
  | "encryption.unlocked"
  | "encryption.rewrapped";

/** Modes of the content encryption in the details of `encryption.mode_changed` (`from`, `to`). */
export type AuditEncryptionMode = "off" | "decrypt" | "on";

/** `CLI` for the encryption actions of the server command line, `SYSTEM` for `encryption.mode_changed`; `USER` only for `access.denied` (a signed in user without administrator rights). */
export type AuditActorType = "ADMIN" | "CLI" | "SYSTEM" | "USER";

export type AuditTargetType = "USER" | "BOARD" | "SETTING" | "PROVIDER" | "TEMPLATE";

export type AuditOutcome = "SUCCESS" | "DENIED";

export type AuditReasonCode = "DATA_SUBJECT_REQUEST" | "ABUSE" | "OTHER" | "ABANDONED";

export type AuditBackupNotice = {key: "Admin.UsersData.backupNotice.general" | "Admin.UsersData.backupNotice.withDays"; days: number | null};

export type AuditActor = {
  type: AuditActorType;
  id: string | null;
  // resolved when the entry is read; `null` if the person doesn't exist anymore
  label: string | null;
};

export type AuditTarget = {
  type: AuditTargetType;
  id: string;
  // resolved when the entry is read; `null` if the object doesn't exist anymore
  label: string | null;
};

export type AuditEntry = {
  id: string;
  occurredAt: string;
  actor: AuditActor;
  // an `AuditAction` or an action unknown to this client
  action: AuditAction | (string & {});
  target: AuditTarget | null;
  outcome: AuditOutcome;
  reasonCode: AuditReasonCode | null;
  ticketRef: string | null;
  details: Record<string, unknown>;
};

export type AuditUserDeletionReceipt = {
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
  backupNotice: AuditBackupNotice;
};

export type AuditBoardDeletionReceipt = {
  auditId: string;
  boardId: string;
  deletedAt: string;
  actorLabel: string;
  reasonCode: AuditReasonCode;
  ticketRef: string | null;
  counts: {notes: number; participants: number};
  backupNotice: AuditBackupNotice;
};

/** One entry with the receipt of a deletion (`user.deleted`, `board.deleted`). */
export type AuditEntryDetail = AuditEntry & {receipt?: AuditUserDeletionReceipt | AuditBoardDeletionReceipt};

export type AuditLogPage = {
  entries: AuditEntry[];
  // `null` on the last page
  nextCursor: string | null;
  // how long entries are kept, from the server configuration
  retentionDays: number;
};

/** Filters and page of `GET /admin/audit-log`; `from` inclusive, `to` exclusive, both RFC 3339. */
export type AuditLogQuery = {
  actions?: string[];
  actorId?: string;
  targetId?: string;
  outcome?: AuditOutcome;
  from?: string;
  to?: string;
  cursor?: string;
  limit?: number;
};

export type AuditLogErrorCode = "INVALID_FILTER" | "INVALID_ID" | "INVALID_CURSOR" | "INVALID_LIMIT" | "AUDIT_ENTRY_NOT_FOUND";
