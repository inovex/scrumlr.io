import {ReactNode} from "react";
import {useTranslation} from "react-i18next";
import {AuditEncryptionMode, AuditEntry} from "types/adminAudit";
import {AdminCard} from "../../components/AdminCard";
import {AuditField} from "./AuditField";
import {isAccessPolicySetting, useAuditTexts} from "./auditLogModel";

// only these fields of the recorded details are read; anything else the server might send (e.g. secrets) is never shown
const text = (value: unknown): string | undefined => (typeof value === "string" && value !== "" ? value : undefined);
const count = (value: unknown): number | undefined => (typeof value === "number" && Number.isFinite(value) ? value : undefined);
const texts = (value: unknown): string[] => (Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : []);

const flag = (value: unknown): boolean | undefined => (typeof value === "boolean" ? value : undefined);

const ENCRYPTION_MODES: AuditEncryptionMode[] = ["off", "decrypt", "on"];
const ENCRYPTION_DIRECTIONS = ["encrypt", "decrypt"] as const;
type EncryptionDirection = (typeof ENCRYPTION_DIRECTIONS)[number];

const PREVIOUS_OWNER_HANDLING = ["DEMOTE_TO_MODERATOR", "REMOVE"] as const;
type PreviousOwnerHandling = (typeof PREVIOUS_OWNER_HANDLING)[number];

/** The recorded details of an action that are meant to be shown, e.g. the values before and after a change of a setting. */
export const AuditEntryChanges = ({entry}: {entry: AuditEntry}) => {
  const {t} = useTranslation();
  const {accessPolicyName} = useAuditTexts();
  const {details} = entry;

  // values of settings may be no text, e.g. a switch or a list; access policies are shown by their names
  const settingValue = (value: unknown): ReactNode => {
    const key = text(details.key) ?? "";
    const name = (item: unknown) => (isAccessPolicySetting(key) ? accessPolicyName(item) : String(item));
    if (Array.isArray(value)) {
      if (value.length === 0) return t("Admin.AuditLog.Entry.emptyValue");
      return (
        <ul className="admin-audit-entry__values">
          {value.map((item, index) => {
            const shown = typeof item === "object" ? JSON.stringify(item) : name(item);
            // values may repeat, so the position is part of the key
            return <li key={`${index}-${shown}`}>{shown}</li>;
          })}
        </ul>
      );
    }
    if (typeof value === "boolean") return value ? t("Admin.AuditLog.Entry.on") : t("Admin.AuditLog.Entry.off");
    if (value === null || value === undefined || value === "") return t("Admin.AuditLog.Entry.emptyValue");
    if (typeof value === "string" || typeof value === "number") return <code>{name(value)}</code>;
    return <code>{JSON.stringify(value)}</code>;
  };

  // modes of the content encryption by their names; unknown modes as they are
  const encryptionMode = (value: unknown): ReactNode => {
    const mode = text(value);
    if (!mode) return t("Admin.AuditLog.Entry.emptyValue");
    return ENCRYPTION_MODES.includes(mode as AuditEncryptionMode) ? t(`Admin.AuditLog.Entry.Encryption.Mode.${mode as AuditEncryptionMode}`) : <code>{mode}</code>;
  };

  // why a migration did not complete: stopped early, or notes that could not be converted
  const migrationStop = (stoppedBy: string | undefined): string | undefined => {
    if (stoppedBy === "error") return t("Admin.AuditLog.Entry.Encryption.stoppedByError");
    if (stoppedBy === "interrupt") return t("Admin.AuditLog.Entry.Encryption.stoppedByInterrupt");
    if ((count(details.failed) ?? 0) > 0) return t("Admin.AuditLog.Entry.Encryption.failedNotes");
    return undefined;
  };

  const rows: ReactNode[] = [];
  const add = (key: string, label: string, value: ReactNode) =>
    rows.push(
      <AuditField key={key} label={label}>
        {value}
      </AuditField>
    );
  const notes: {id: string; text: string}[] = [];

  const addDirection = () => {
    const direction = text(details.direction);
    if (!direction) return;
    const known = ENCRYPTION_DIRECTIONS.includes(direction as EncryptionDirection);
    add(
      "direction",
      t("Admin.AuditLog.Entry.Encryption.direction"),
      known ? t(`Admin.AuditLog.Entry.Encryption.Direction.${direction as EncryptionDirection}`) : <code>{direction}</code>
    );
  };
  const addCount = (key: string, label: string) => {
    const value = count(details[key]);
    if (value !== undefined) add(key, label, value);
  };
  // whether a run of the command line completed and, if not, why; the counters then show the work done so far
  const addResult = (reason?: string) => {
    const completed = flag(details.completed);
    if (completed === undefined) return;
    add(
      "result",
      t("Admin.AuditLog.Entry.Encryption.result"),
      completed ? t("Admin.AuditLog.Entry.Encryption.completed") : (reason ?? t("Admin.AuditLog.Entry.Encryption.notCompleted"))
    );
    if (!completed) notes.push({id: "partialCounts", text: t("Admin.AuditLog.Entry.Encryption.partialCounts")});
  };

  switch (entry.action) {
    case "settings.updated":
      add("before", t("Admin.AuditLog.Entry.before"), settingValue(details.oldValue));
      add("after", t("Admin.AuditLog.Entry.after"), settingValue(details.newValue));
      break;
    case "provider.created":
    case "provider.deleted":
    case "provider.enabled":
    case "provider.disabled": {
      const slug = text(details.slug);
      const type = text(details.type);
      if (slug) add("slug", t("Admin.AuditLog.Entry.identifier"), <code>{slug}</code>);
      if (type) add("type", t("Admin.AuditLog.Entry.providerType"), type);
      notes.push({id: "secrets", text: t("Admin.AuditLog.Entry.secretsHidden")});
      break;
    }
    case "template.created":
    case "template.updated":
    case "template.deleted": {
      const columns = count(details.columnCount);
      if (columns !== undefined) add("columns", t("Admin.AuditLog.Entry.columns"), columns);
      break;
    }
    case "user.searched": {
      const results = count(details.resultCount);
      const matchedBy = texts(details.matchedBy);
      if (results !== undefined) add("results", t("Admin.AuditLog.Entry.resultCount"), t("Admin.AuditLog.Entry.results", {count: results}));
      if (matchedBy.length > 0) add("matchedBy", t("Admin.AuditLog.Entry.matchedBy"), matchedBy.join(", "));
      notes.push({id: "searchTerm", text: t("Admin.AuditLog.Entry.searchTermHidden")});
      break;
    }
    case "access.denied": {
      const method = text(details.method);
      const route = text(details.route);
      if (method || route) add("request", t("Admin.AuditLog.Entry.request"), <code>{[method, route].filter(Boolean).join(" ")}</code>);
      break;
    }
    case "board.owner_transferred": {
      const newOwner = text(details.newOwnerId);
      const previousOwner = text(details.previousOwnerId);
      const handling = text(details.previousOwner);
      if (newOwner) add("newOwner", t("Admin.AuditLog.Entry.newOwner"), <code>{newOwner}</code>);
      if (previousOwner) add("previousOwner", t("Admin.AuditLog.Entry.previousOwner"), <code>{previousOwner}</code>);
      if (handling && PREVIOUS_OWNER_HANDLING.includes(handling as PreviousOwnerHandling)) {
        notes.push({id: "previousOwner", text: t(`Admin.AuditLog.Entry.PreviousOwnerHandling.${handling as PreviousOwnerHandling}`)});
      }
      break;
    }
    case "encryption.mode_changed": {
      add("before", t("Admin.AuditLog.Entry.before"), encryptionMode(details.from));
      add("after", t("Admin.AuditLog.Entry.after"), encryptionMode(details.to));
      const instance = text(details.instance);
      if (instance) add("instance", t("Admin.AuditLog.Entry.Encryption.instance"), <code>{instance}</code>);
      break;
    }
    case "encryption.migration_started": {
      addDirection();
      addCount("workers", t("Admin.AuditLog.Entry.Encryption.workers"));
      // the server leaves out a rate limit of zero, which means no limit
      const rate = count(details.maxRowsPerSecond);
      add(
        "rateLimit",
        t("Admin.AuditLog.Entry.Encryption.rateLimit"),
        rate ? t("Admin.AuditLog.Entry.Encryption.perSecond", {count: rate}) : t("Admin.AuditLog.Entry.Encryption.noRateLimit")
      );
      break;
    }
    case "encryption.migration_finished": {
      const stoppedBy = text(details.stoppedBy);
      addDirection();
      addResult(migrationStop(stoppedBy));
      addCount("notes", t("Admin.AuditLog.Entry.Encryption.notes"));
      addCount("boards", t("Admin.AuditLog.Entry.Encryption.boards"));
      addCount("failed", t("Admin.AuditLog.Entry.Encryption.failed"));
      // after an error the server doesn't determine the notes still to be converted
      if (stoppedBy !== "error") addCount("remaining", t("Admin.AuditLog.Entry.Encryption.remaining"));
      addCount("changed", t("Admin.AuditLog.Entry.Encryption.changed"));
      addCount("lockedBoards", t("Admin.AuditLog.Entry.Encryption.lockedBoards"));
      addCount("deletedBoards", t("Admin.AuditLog.Entry.Encryption.deletedBoards"));
      // board keys are only deleted when decrypting
      if (text(details.direction) === "decrypt") addCount("boardKeysDeleted", t("Admin.AuditLog.Entry.Encryption.boardKeysDeleted"));
      break;
    }
    case "encryption.locked":
    case "encryption.unlocked": {
      const constraint = text(details.constraint);
      if (constraint) add("constraint", t("Admin.AuditLog.Entry.Encryption.constraint"), <code>{constraint}</code>);
      notes.push({
        id: "plaintextLock",
        text: entry.action === "encryption.locked" ? t("Admin.AuditLog.Entry.Encryption.lockedNote") : t("Admin.AuditLog.Entry.Encryption.unlockedNote"),
      });
      break;
    }
    case "encryption.rewrapped":
      addCount("activeVersion", t("Admin.AuditLog.Entry.Encryption.activeVersion"));
      addResult();
      addCount("rewrapped", t("Admin.AuditLog.Entry.Encryption.rewrapped"));
      addCount("skipped", t("Admin.AuditLog.Entry.Encryption.skipped"));
      addCount("remaining", t("Admin.AuditLog.Entry.Encryption.remainingKeys"));
      break;
    default:
      break;
  }

  // board changes caused by the deletion of a user
  if (entry.action === "board.deleted" || entry.action === "board.owner_transferred") {
    const causedBy = text(details.causedByUser);
    if (causedBy) add("causedBy", t("Admin.AuditLog.Entry.causedByUser"), <code>{causedBy}</code>);
  }

  if (rows.length === 0 && notes.length === 0) return null;

  return (
    <AdminCard title={t("Admin.AuditLog.Entry.changes")}>
      {rows.length > 0 && <dl className="admin-audit-entry__fields">{rows}</dl>}
      {notes.map(({id, text: note}) => (
        <p key={id} className="admin-audit-entry__note">
          {note}
        </p>
      ))}
    </AdminCard>
  );
};
