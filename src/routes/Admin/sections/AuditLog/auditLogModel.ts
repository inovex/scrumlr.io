import {useCallback} from "react";
import {useTranslation} from "react-i18next";
import {AuditAction, AuditActor, AuditLogQuery, AuditOutcome, AuditTarget} from "types/adminAudit";
import {dynamicTranslationKey} from "utils/i18n";
import {ADMIN_BASE_PATH, ADMIN_SECTIONS} from "../../sections";

export const AUDIT_LOG_PATH = `${ADMIN_BASE_PATH}/${ADMIN_SECTIONS.AuditLog.path}`;
export const auditEntryPath = (id: string) => `${AUDIT_LOG_PATH}/${encodeURIComponent(id)}`;

// state of the navigation from the list to an entry, so the way back keeps the filters
export type AuditLogLocationState = {listSearch?: string};

/** Every action known to this page, in the order of the action filter. */
export const AUDIT_ACTIONS: AuditAction[] = [
  "settings.updated",
  "provider.created",
  "provider.deleted",
  "provider.enabled",
  "provider.disabled",
  "template.created",
  "template.updated",
  "template.deleted",
  "admin.granted",
  "admin.revoked",
  "user.searched",
  "user.exported",
  "user.deleted",
  "board.deleted",
  "board.owner_transferred",
  "access.denied",
];

export const isKnownAction = (action: string): action is AuditAction => AUDIT_ACTIONS.includes(action as AuditAction);

const OUTCOMES: AuditOutcome[] = ["SUCCESS", "DENIED"];
const TARGET_TYPES = ["USER", "BOARD", "SETTING", "PROVIDER", "TEMPLATE"] as const;
const REASON_CODES = ["DATA_SUBJECT_REQUEST", "ABUSE", "OTHER", "ABANDONED"] as const;

const ID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

// the end of an id, enough to tell deleted people and objects apart without showing the whole id
const idEnd = (id: string) => id.slice(-4);

// ---------- times ----------

/** The time in UTC, e.g. "2026-12-04 14:32 UTC"; a value that is no time is returned as it is. */
export const formatUtc = (iso: string): string => {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return `${date.toISOString().slice(0, 16).replace("T", " ")} UTC`;
};

/** The time in the time zone and language of the reader. */
export const formatLocal = (iso: string, language: string): string => {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  try {
    return new Intl.DateTimeFormat(language, {dateStyle: "medium", timeStyle: "short"}).format(date);
  } catch {
    return date.toLocaleString();
  }
};

// ---------- filters ----------

export type AuditFilterValues = {
  actions: string[];
  outcome: "" | AuditOutcome;
  // local days as `YYYY-MM-DD`, both inclusive
  from: string;
  to: string;
  targetId: string;
  actorId: string;
};

export type AuditFilterField = "from" | "to" | "targetId" | "actorId";
export type AuditFilterError = "invalidId" | "invalidDate" | "fromAfterTo";
export type AuditFilterErrors = Partial<Record<AuditFilterField, AuditFilterError>>;

export const EMPTY_FILTERS: AuditFilterValues = {actions: [], outcome: "", from: "", to: "", targetId: "", actorId: ""};

// the local day of `YYYY-MM-DD`, or undefined if there is no such day
const parseDay = (value: string): Date | undefined => {
  const match = DATE_PATTERN.exec(value);
  if (!match) return undefined;
  const [year, month, day] = [Number(match[1]), Number(match[2]), Number(match[3])];
  const date = new Date(year, month - 1, day);
  if (date.getFullYear() !== year || date.getMonth() !== month - 1 || date.getDate() !== day) return undefined;
  return date;
};

const nextDay = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate() + 1);

/**
 * Checks the filters and turns them into the query of the server: whole local days (`to` includes its day),
 * ids without surrounding spaces. Invalid values are left out of the query and reported by field.
 */
export const toQuery = (values: AuditFilterValues): {query: AuditLogQuery; errors: AuditFilterErrors} => {
  const query: AuditLogQuery = {};
  const errors: AuditFilterErrors = {};

  if (values.actions.length > 0) query.actions = values.actions;
  if (values.outcome) query.outcome = values.outcome;

  const from = values.from ? parseDay(values.from) : undefined;
  const to = values.to ? parseDay(values.to) : undefined;
  if (values.from && !from) errors.from = "invalidDate";
  if (values.to && !to) errors.to = "invalidDate";
  if (from && to && from.getTime() > to.getTime()) {
    errors.from = "fromAfterTo";
  } else {
    if (from) query.from = from.toISOString();
    if (to) query.to = nextDay(to).toISOString();
  }

  (["targetId", "actorId"] as const).forEach((field) => {
    const id = values[field].trim();
    if (!id) return;
    if (ID_PATTERN.test(id)) {
      query[field] = id;
    } else {
      errors[field] = "invalidId";
    }
  });

  return {query, errors};
};

/** Reads the filters from the address; values that can't be shown in their field (e.g. an invalid date) are dropped. */
export const filtersFromSearch = (search: URLSearchParams): AuditFilterValues => {
  const outcome = search.get("outcome") ?? "";
  const day = (value: string | null) => (value && parseDay(value) ? value : "");
  return {
    actions: search
      .getAll("action")
      .flatMap((value) => value.split(","))
      .map((action) => action.trim())
      .filter(Boolean),
    outcome: OUTCOMES.includes(outcome as AuditOutcome) ? (outcome as AuditOutcome) : "",
    from: day(search.get("from")),
    to: day(search.get("to")),
    targetId: search.get("targetId") ?? "",
    actorId: search.get("actorId") ?? "",
  };
};

/** Reads and checks the filters of the address; invalid dates are reported, though their field can't show them. */
export const parseSearch = (search: URLSearchParams) => {
  const values = filtersFromSearch(search);
  const {query, errors} = toQuery({...values, from: search.get("from") ?? "", to: search.get("to") ?? ""});
  return {values, query, errors};
};

/** The address query of the filters, without empty values; actions as one comma separated value. */
export const toSearch = (values: AuditFilterValues): URLSearchParams => {
  const search = new URLSearchParams();
  if (values.actions.length > 0) search.set("action", values.actions.join(","));
  if (values.outcome) search.set("outcome", values.outcome);
  if (values.from) search.set("from", values.from);
  if (values.to) search.set("to", values.to);
  if (values.targetId.trim()) search.set("targetId", values.targetId.trim());
  if (values.actorId.trim()) search.set("actorId", values.actorId.trim());
  return search;
};

export const hasFilters = (query: AuditLogQuery) => Object.entries(query).some(([key, value]) => key !== "cursor" && key !== "limit" && value !== undefined);

// ---------- texts ----------

/** Texts of actors, actions, targets and reasons; unknown values of the server are shown as they are. */
export const useAuditTexts = () => {
  const {t} = useTranslation();

  const actorLabel = useCallback(
    (actor: AuditActor): string => {
      if (actor.type === "CLI") return t("Admin.AuditLog.serverCli");
      if (actor.label) return actor.label;
      if (actor.type === "SYSTEM") return t("Admin.AuditLog.system");
      if (actor.id) return t("Admin.AuditLog.deletedUser", {id: idEnd(actor.id)});
      return t("Admin.AuditLog.unknownActor");
    },
    [t]
  );

  const actionLabel = useCallback((action: string): string | undefined => (isKnownAction(action) ? t(dynamicTranslationKey(`Admin.AuditLog.actions.${action}`)) : undefined), [t]);

  const targetTypeLabel = useCallback(
    (type: string): string => (TARGET_TYPES.includes(type as (typeof TARGET_TYPES)[number]) ? t(`Admin.AuditLog.TargetType.${type as (typeof TARGET_TYPES)[number]}`) : type),
    [t]
  );

  /** Type and name of the target; a target that doesn't exist anymore is shown as deleted with the end of its id. */
  const targetLabel = useCallback(
    (target: AuditTarget): {type?: string; name: string; deleted: boolean} => {
      if (target.label) return {type: targetTypeLabel(target.type), name: target.label, deleted: false};
      if (target.type === "USER") return {name: t("Admin.AuditLog.deletedUser", {id: idEnd(target.id)}), deleted: true};
      return {type: targetTypeLabel(target.type), name: t("Admin.AuditLog.deletedTarget", {id: idEnd(target.id)}), deleted: true};
    },
    [t, targetTypeLabel]
  );

  const reasonLabel = useCallback(
    (reason: string): string => (REASON_CODES.includes(reason as (typeof REASON_CODES)[number]) ? t(`Admin.AuditLog.Reason.${reason as (typeof REASON_CODES)[number]}`) : reason),
    [t]
  );

  const outcomeLabel = useCallback(
    (outcome: string): string => (OUTCOMES.includes(outcome as AuditOutcome) ? t(`Admin.AuditLog.Outcome.${outcome as AuditOutcome}`) : outcome),
    [t]
  );

  return {actorLabel, actionLabel, targetLabel, reasonLabel, outcomeLabel};
};
