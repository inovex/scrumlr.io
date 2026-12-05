import {useCallback, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {Link, useLocation, useParams} from "react-router";
import {AdminAuditAPI} from "api/adminAudit";
import {ApiError} from "api/apiError";
import {AuditEntryDetail} from "types/adminAudit";
import {ArrowLeftIcon} from "components/Icon";
import {AdminPageHeader} from "../../components/AdminPageHeader";
import {AdminCard} from "../../components/AdminCard";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {AuditEntryChanges} from "./AuditEntryChanges";
import {AuditField} from "./AuditField";
import {AuditReceipt} from "./AuditReceipt";
import {AuditTime} from "./AuditTime";
import {AUDIT_LOG_PATH, AuditLogListState, AuditLogLocationState, useAuditTexts} from "./auditLogModel";

type LoadState = {status: "loading"} | {status: "loaded"; entry: AuditEntryDetail} | {status: "notFound"} | {status: "error"};

// codes of an entry that doesn't exist (anymore), e.g. after the retention period or with a mistyped address
const NOT_FOUND_CODES = ["AUDIT_ENTRY_NOT_FOUND", "INVALID_ID"];

const ID = "admin-audit-entry";

/**
 * Page of one audit log entry: who did what to which target and when, the recorded details of the action
 * (only the fields meant to be shown, never secrets or contents) and the receipt of a deletion.
 */
export const AuditLogEntry = () => {
  const {t} = useTranslation();
  const {id = ""} = useParams();
  const location = useLocation();
  const {actorLabel, actionLabel, targetLabel, reasonLabel, outcomeLabel} = useAuditTexts();

  const [state, setState] = useState<LoadState>({status: "loading"});
  const loadRequest = useRef(0);

  // the way back shows the filters and the page the entry was opened from
  const {listSearch = "", listCursors = []} = (location.state as AuditLogLocationState | null) ?? {};
  const backTo = listSearch ? `${AUDIT_LOG_PATH}?${listSearch}` : AUDIT_LOG_PATH;
  const backState: AuditLogListState = {paging: {search: listSearch, cursors: listCursors}};

  const load = useCallback(() => {
    loadRequest.current += 1;
    const request = loadRequest.current;
    setState({status: "loading"});
    AdminAuditAPI.getAuditEntry(id)
      .then((entry) => {
        if (request !== loadRequest.current) return;
        setState({status: "loaded", entry});
      })
      .catch((error: unknown) => {
        if (request !== loadRequest.current) return;
        const notFound = error instanceof ApiError && NOT_FOUND_CODES.includes(error.code ?? "");
        setState({status: notFound ? "notFound" : "error"});
      });
  }, [id]);

  useEffect(() => {
    load();
  }, [load]);

  const renderEntry = (entry: AuditEntryDetail) => {
    const sentence = actionLabel(entry.action);
    const target = entry.target ? targetLabel(entry.target) : undefined;
    return (
      <>
        <AdminCard>
          <dl className="admin-audit-entry__fields">
            <AuditField label={t("Admin.AuditLog.Entry.time")}>
              <AuditTime iso={entry.occurredAt} />
            </AuditField>
            <AuditField label={t("Admin.AuditLog.Entry.actor")}>{actorLabel(entry.actor)}</AuditField>
            <AuditField label={t("Admin.AuditLog.Entry.action")}>{sentence ? <span>{sentence}</span> : <code>{entry.action}</code>}</AuditField>
            <AuditField label={t("Admin.AuditLog.Entry.outcome")}>{outcomeLabel(entry.outcome)}</AuditField>
            {target && (
              <AuditField label={t("Admin.AuditLog.Entry.target")}>
                {target.type && <span className="admin-audit__target-type">{target.type}</span>}
                <span className={classNames("admin-audit__target-name", {"admin-audit__target-name--deleted": target.deleted})}>{target.name}</span>
              </AuditField>
            )}
            {entry.ticketRef && <AuditField label={t("Admin.AuditLog.Entry.reference")}>{entry.ticketRef}</AuditField>}
            {entry.reasonCode && <AuditField label={t("Admin.AuditLog.Entry.reason")}>{reasonLabel(entry.reasonCode)}</AuditField>}
          </dl>
        </AdminCard>
        <AuditEntryChanges entry={entry} />
        {entry.receipt && <AuditReceipt receipt={entry.receipt} />}
      </>
    );
  };

  const renderContent = () => {
    switch (state.status) {
      case "loading":
        return <AdminLoading />;
      case "notFound":
        return <p className="admin-audit__empty">{t("Admin.AuditLog.Entry.notFound")}</p>;
      case "error":
        return <AdminLoadError message={t("Admin.AuditLog.Entry.loadError")} onRetry={load} />;
      default:
        return renderEntry(state.entry);
    }
  };

  return (
    <section className="admin-section admin-audit-entry" aria-labelledby={`${ID}-title`}>
      <AdminPageHeader title={t("Admin.AuditLog.Entry.title")} description={t("Admin.AuditLog.Entry.description")} titleId={`${ID}-title`} />
      <div className="admin-section__content">
        <Link to={backTo} state={backState} className="admin-audit-entry__back">
          <ArrowLeftIcon aria-hidden />
          {t("Admin.AuditLog.Entry.backToList")}
        </Link>
        {renderContent()}
      </div>
    </section>
  );
};
