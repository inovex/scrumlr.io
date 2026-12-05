import {FormEvent, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {AuditOutcome} from "types/adminAudit";
import {getColorClassName} from "constants/colors";
import {ArrowDownIcon} from "components/Icon";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {activeFilterCount, AUDIT_ACTIONS, AuditFilterErrors, AuditFilterField, AuditFilterValues, EMPTY_FILTERS, isKnownAction, toQuery, useAuditTexts} from "./auditLogModel";

type AuditLogFiltersProps = {
  // the filters of the address and the errors found in them
  values: AuditFilterValues;
  errors: AuditFilterErrors;
  // the filters of the address are invalid (found here or by the server), so nothing was loaded
  rejected: boolean;
  onApply: (values: AuditFilterValues) => void;
  onClear: () => void;
};

const ID = "admin-audit-filters";
const fieldId = (field: AuditFilterField) => `${ID}-${field}`;
const errorId = (field: AuditFilterField) => `${fieldId(field)}-error`;
const BODY_ID = `${ID}-body`;
const LOCAL_TIME_HINT_ID = `${ID}-local-time`;
const TARGET_HINT_ID = `${ID}-target-hint`;
const ACTOR_HINT_ID = `${ID}-actor-hint`;
const FIELD_ORDER: AuditFilterField[] = ["from", "to", "targetId", "actorId"];

/**
 * Filters of the audit log: actions (several at once), outcome, a range of local days, target and actor id.
 * Collapsed until opened; opened right away when the address has filters or they are invalid.
 * Changes take effect with "Apply filters"; invalid values are explained at their field and nothing is loaded.
 */
export const AuditLogFilters = ({values, errors, rejected, onApply, onClear}: AuditLogFiltersProps) => {
  const {t} = useTranslation();
  const {actionLabel} = useAuditTexts();
  const activeCount = activeFilterCount(values);
  const [open, setOpen] = useState(activeCount > 0 || rejected);
  const [draft, setDraft] = useState(values);
  const [fieldErrors, setFieldErrors] = useState(errors);
  const formRef = useRef<HTMLFormElement>(null);

  // the address changed, e.g. by the back button of the browser: show its filters
  useEffect(() => {
    setDraft(values);
    setFieldErrors(errors);
  }, [values, errors]);

  // invalid filters are explained at the filters, so they must be visible
  useEffect(() => {
    if (rejected) setOpen(true);
  }, [rejected]);

  const change = <K extends keyof AuditFilterValues>(key: K, value: AuditFilterValues[K]) => {
    setDraft((current) => ({...current, [key]: value}));
    // the explanation of a changed field is outdated; a date range is checked as a whole
    const outdated: string[] = key === "from" || key === "to" ? ["from", "to"] : [key];
    setFieldErrors((current) => Object.fromEntries(Object.entries(current).filter(([field]) => !outdated.includes(field))));
  };

  const toggleAction = (action: string, checked: boolean) => {
    const others = draft.actions.filter((candidate) => candidate !== action);
    change("actions", checked ? [...others, action] : others);
  };

  const apply = (event: FormEvent) => {
    event.preventDefault();
    // actions unknown to this page can't be chosen here, so they are left out
    const next = {...draft, actions: draft.actions.filter(isKnownAction)};
    const {errors: found} = toQuery(next);
    setFieldErrors(found);
    const firstInvalid = FIELD_ORDER.find((field) => found[field]);
    if (firstInvalid) {
      formRef.current?.querySelector<HTMLElement>(`#${fieldId(firstInvalid)}`)?.focus();
      return;
    }
    onApply(next);
  };

  const clear = () => {
    setDraft(EMPTY_FILTERS);
    setFieldErrors({});
    onClear();
  };

  const describedBy = (field: AuditFilterField, ...hints: string[]) => [...hints, fieldErrors[field] && errorId(field)].filter(Boolean).join(" ") || undefined;

  const renderError = (field: AuditFilterField) => {
    const error = fieldErrors[field];
    return (
      error && (
        <p id={errorId(field)} className="admin-audit-filters__error">
          {t(`Admin.AuditLog.Filters.${error}`)}
        </p>
      )
    );
  };

  const renderDate = (field: "from" | "to") => (
    <div className="admin-audit-filters__field">
      <label htmlFor={fieldId(field)} className="admin-audit-filters__label">
        {t(`Admin.AuditLog.Filters.${field}`)}
      </label>
      <input
        id={fieldId(field)}
        type="date"
        className="admin-audit-filters__input"
        value={draft[field]}
        onChange={(event) => change(field, event.target.value)}
        aria-invalid={fieldErrors[field] ? true : undefined}
        aria-describedby={describedBy(field, LOCAL_TIME_HINT_ID)}
      />
      {renderError(field)}
    </div>
  );

  const renderText = (field: "targetId" | "actorId", hintId: string, hintKey: "targetHint" | "actorHint") => (
    <div className="admin-audit-filters__field admin-audit-filters__field--id">
      <label htmlFor={fieldId(field)} className="admin-audit-filters__label">
        {t(`Admin.AuditLog.Filters.${field}`)}
      </label>
      <input
        id={fieldId(field)}
        type="text"
        className="admin-audit-filters__input admin-audit-filters__input--id"
        autoComplete="off"
        spellCheck={false}
        value={draft[field]}
        onChange={(event) => change(field, event.target.value)}
        aria-invalid={fieldErrors[field] ? true : undefined}
        aria-describedby={describedBy(field, hintId)}
      />
      <p id={hintId} className="admin-audit-filters__hint">
        {t(`Admin.AuditLog.Filters.${hintKey}`)}
      </p>
      {renderError(field)}
    </div>
  );

  return (
    <AdminCard className="admin-audit-filters">
      <h2 className="admin-audit-filters__title">
        <button type="button" className="admin-audit-filters__toggle" aria-expanded={open} aria-controls={BODY_ID} onClick={() => setOpen((current) => !current)}>
          <ArrowDownIcon className={classNames("admin-audit-filters__toggle-icon", {"admin-audit-filters__toggle-icon--open": open})} aria-hidden />
          {t("Admin.AuditLog.Filters.title")}
          {activeCount > 0 && " "}
          {activeCount > 0 && <AdminStatusBadge>{t("Admin.AuditLog.Filters.active", {count: activeCount})}</AdminStatusBadge>}
        </button>
      </h2>
      <div id={BODY_ID}>
        {open && (
          <form ref={formRef} className="admin-audit-filters__form" aria-label={t("Admin.AuditLog.Filters.title")} onSubmit={apply} noValidate>
            {rejected && (
              <p className="admin-audit-filters__rejected" role="alert">
                {t("Admin.AuditLog.Filters.invalid")}
              </p>
            )}
            <div className="admin-audit-filters__row">
              <div className="admin-audit-filters__field">
                <label htmlFor={`${ID}-outcome`} className="admin-audit-filters__label">
                  {t("Admin.AuditLog.Filters.outcome")}
                </label>
                <select
                  id={`${ID}-outcome`}
                  className="admin-audit-filters__input"
                  value={draft.outcome}
                  onChange={(event) => change("outcome", event.target.value as "" | AuditOutcome)}
                >
                  <option value="">{t("Admin.AuditLog.Filters.allOutcomes")}</option>
                  <option value="SUCCESS">{t("Admin.AuditLog.Outcome.SUCCESS")}</option>
                  <option value="DENIED">{t("Admin.AuditLog.Outcome.DENIED")}</option>
                </select>
              </div>
              {renderDate("from")}
              {renderDate("to")}
            </div>
            <p id={LOCAL_TIME_HINT_ID} className="admin-audit-filters__hint">
              {t("Admin.AuditLog.Filters.localTime")}
            </p>
            <div className="admin-audit-filters__row">
              {renderText("targetId", TARGET_HINT_ID, "targetHint")}
              {renderText("actorId", ACTOR_HINT_ID, "actorHint")}
            </div>
            <fieldset className="admin-audit-filters__actions" aria-describedby={fieldErrors.actions ? errorId("actions") : undefined}>
              <legend className="admin-audit-filters__label">{t("Admin.AuditLog.Filters.action")}</legend>
              <div className="admin-audit-filters__action-list">
                {AUDIT_ACTIONS.map((action) => (
                  <label key={action} className="admin-audit-filters__checkbox">
                    <input type="checkbox" checked={draft.actions.includes(action)} onChange={(event) => toggleAction(action, event.target.checked)} />
                    {actionLabel(action)}
                  </label>
                ))}
              </div>
              {renderError("actions")}
            </fieldset>
            <div className="admin-audit-filters__buttons">
              <button type="submit" className={classNames("button", "button--primary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))}>
                {t("Admin.AuditLog.Filters.apply")}
              </button>
              <button type="button" className={classNames("button", "button--secondary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))} onClick={clear}>
                {t("Admin.AuditLog.Filters.clear")}
              </button>
            </div>
          </form>
        )}
      </div>
    </AdminCard>
  );
};
