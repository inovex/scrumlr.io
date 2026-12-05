import {ReactNode} from "react";
import {useTranslation} from "react-i18next";
import {AuditEntry} from "types/adminAudit";
import {AdminCard} from "../../components/AdminCard";
import {AuditField} from "./AuditField";
import {isAccessPolicySetting, useAuditTexts} from "./auditLogModel";

// only these fields of the recorded details are read; anything else the server might send (e.g. secrets) is never shown
const text = (value: unknown): string | undefined => (typeof value === "string" && value !== "" ? value : undefined);
const count = (value: unknown): number | undefined => (typeof value === "number" && Number.isFinite(value) ? value : undefined);
const texts = (value: unknown): string[] => (Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : []);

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

  const rows: ReactNode[] = [];
  const add = (key: string, label: string, value: ReactNode) =>
    rows.push(
      <AuditField key={key} label={label}>
        {value}
      </AuditField>
    );
  const notes: {id: string; text: string}[] = [];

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
