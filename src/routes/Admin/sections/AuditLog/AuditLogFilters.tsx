import {FormEvent, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {AuditOutcome} from "types/adminAudit";
import {getColorClassName} from "constants/colors";
import {AdminCard} from "../../components/AdminCard";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {AUDIT_ACTIONS, AuditFilterErrors, AuditFilterField, AuditFilterValues, EMPTY_FILTERS, toQuery, useAuditTexts} from "./auditLogModel";

type AuditLogFiltersProps = {
  // the filters of the address and their errors
  values: AuditFilterValues;
  errors: AuditFilterErrors;
  // the server rejected the filters of the address
  rejected: boolean;
  onApply: (values: AuditFilterValues) => void;
  onClear: () => void;
};

const ID = "admin-audit-filters";
const fieldId = (field: AuditFilterField) => `${ID}-${field}`;
const errorId = (field: AuditFilterField) => `${fieldId(field)}-error`;
const ID_HINT_ID = `${ID}-id-hint`;
const FIELD_ORDER: AuditFilterField[] = ["from", "to", "targetId", "actorId"];

/**
 * Filters of the audit log: actions (several at once), outcome, a range of local days, target id and actor id.
 * Changes take effect with "Apply filters"; invalid values are explained at their field and nothing is loaded.
 */
export const AuditLogFilters = ({values, errors, rejected, onApply, onClear}: AuditLogFiltersProps) => {
  const {t} = useTranslation();
  const {actionLabel} = useAuditTexts();
  const [draft, setDraft] = useState(values);
  const [fieldErrors, setFieldErrors] = useState(errors);
  const formRef = useRef<HTMLFormElement>(null);

  // the address changed, e.g. by the back button of the browser: show its filters
  useEffect(() => {
    setDraft(values);
    setFieldErrors(errors);
  }, [values, errors]);

  const change = <K extends keyof AuditFilterValues>(key: K, value: AuditFilterValues[K]) => {
    setDraft((current) => ({...current, [key]: value}));
    // the explanation of a changed field is outdated; a date range is checked as a whole
    const outdated: AuditFilterField[] = key === "from" || key === "to" ? ["from", "to"] : key === "targetId" || key === "actorId" ? [key] : [];
    if (outdated.length > 0) {
      setFieldErrors((current) => Object.fromEntries(Object.entries(current).filter(([field]) => !outdated.includes(field as AuditFilterField))));
    }
  };

  const toggleAction = (action: string, checked: boolean) =>
    change("actions", checked ? [...draft.actions.filter((candidate) => candidate !== action), action] : draft.actions.filter((candidate) => candidate !== action));

  const apply = (event: FormEvent) => {
    event.preventDefault();
    // actions unknown to this page can't be chosen here, so they are left out
    const next = {...draft, actions: draft.actions.filter((action) => AUDIT_ACTIONS.some((known) => known === action))};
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

  const errorText = (field: AuditFilterField) => {
    const error = fieldErrors[field];
    return error ? t(`Admin.AuditLog.Filters.${error}`) : undefined;
  };

  const describedBy = (field: AuditFilterField, ...others: string[]) => [...others, fieldErrors[field] && errorId(field)].filter(Boolean).join(" ") || undefined;

  const renderError = (field: AuditFilterField) =>
    fieldErrors[field] && (
      <p id={errorId(field)} className="admin-audit-filters__error">
        {errorText(field)}
      </p>
    );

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
        aria-describedby={describedBy(field)}
      />
      {renderError(field)}
    </div>
  );

  const renderId = (field: "targetId" | "actorId") => (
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
        aria-describedby={describedBy(field, ID_HINT_ID)}
      />
      {renderError(field)}
    </div>
  );

  return (
    <AdminCard className="admin-audit-filters">
      <form ref={formRef} className="admin-audit-filters__form" aria-labelledby={`${ID}-title`} onSubmit={apply} noValidate>
        <h2 id={`${ID}-title`} className="admin-audit-filters__title">
          {t("Admin.AuditLog.Filters.title")}
        </h2>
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
        <div className="admin-audit-filters__row">
          {renderId("targetId")}
          {renderId("actorId")}
        </div>
        <p id={ID_HINT_ID} className="admin-audit-filters__hint">
          {t("Admin.AuditLog.Filters.idHint")}
        </p>
        <fieldset className="admin-audit-filters__actions">
          <legend className="admin-audit-filters__label">{t("Admin.AuditLog.Filters.action")}</legend>
          <div className="admin-audit-filters__action-list">
            {AUDIT_ACTIONS.map((action) => (
              <label key={action} className="admin-audit-filters__checkbox">
                <input type="checkbox" checked={draft.actions.includes(action)} onChange={(event) => toggleAction(action, event.target.checked)} />
                {actionLabel(action)}
              </label>
            ))}
          </div>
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
    </AdminCard>
  );
};
