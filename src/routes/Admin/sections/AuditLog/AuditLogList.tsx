import {useCallback, useEffect, useMemo, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useSearchParams} from "react-router";
import classNames from "classnames";
import {AdminAuditAPI} from "api/adminAudit";
import {ApiError} from "api/apiError";
import {AuditEntry, AuditLogPage, AuditLogQuery} from "types/adminAudit";
import {getColorClassName} from "constants/colors";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {AuditLogFilters} from "./AuditLogFilters";
import {AuditTime} from "./AuditTime";
import {auditEntryPath, AuditFilterValues, EMPTY_FILTERS, AuditLogLocationState, hasFilters, parseSearch, toSearch, useAuditTexts} from "./auditLogModel";

type LoadState = {status: "loading"} | {status: "loaded"; page: AuditLogPage} | {status: "error"} | {status: "rejected"};

// codes of a rejected filter, explained at the filters instead of as a load error
const FILTER_ERROR_CODES = ["INVALID_FILTER", "INVALID_ID"];

// id of the page heading, set by the section
const HEADING_ID = "admin-section-AuditLog";

/**
 * List of the audit log, newest first, filtered by the query of the address (so it can be shared and the back button works)
 * and loaded page by page with the cursors of the server. The cursors of the pages before are remembered for "Previous page".
 */
export const AuditLogList = () => {
  const {t} = useTranslation();
  const {actorLabel, actionLabel, targetLabel} = useAuditTexts();
  const [searchParams, setSearchParams] = useSearchParams();
  const search = searchParams.toString();
  const {values, query: filterQuery, errors} = useMemo(() => parseSearch(new URLSearchParams(search)), [search]);

  // cursors of the shown page and the pages before it; they belong to the filters they were loaded with
  const [paging, setPaging] = useState<{search: string; cursors: (string | undefined)[]}>({search, cursors: [undefined]});
  const cursors = paging.search === search ? paging.cursors : [undefined];
  const cursor = cursors[cursors.length - 1];

  const [state, setState] = useState<LoadState>({status: "loading"});
  const [retentionDays, setRetentionDays] = useState<number>();
  const [reloads, setReloads] = useState(0);
  // answers of earlier requests are ignored, e.g. of filters that were changed while loading
  const loadRequest = useRef(0);

  const query = useMemo<AuditLogQuery>(() => (cursor ? {...filterQuery, cursor} : filterQuery), [filterQuery, cursor]);

  useEffect(() => {
    loadRequest.current += 1;
    const request = loadRequest.current;
    setState({status: "loading"});
    AdminAuditAPI.getAuditLog(query)
      .then((page) => {
        if (request !== loadRequest.current) return;
        setState({status: "loaded", page});
        setRetentionDays(page.retentionDays);
      })
      .catch((error: unknown) => {
        if (request !== loadRequest.current) return;
        const rejected = error instanceof ApiError && error.status === 400 && FILTER_ERROR_CODES.includes(error.code ?? "");
        setState({status: rejected ? "rejected" : "error"});
      });
  }, [query, reloads]);

  const reload = useCallback(() => setReloads((count) => count + 1), []);

  const applyFilters = (next: AuditFilterValues) => {
    const nextSearch = toSearch(next);
    if (nextSearch.toString() === search) {
      // the same filters again start at the first page
      setPaging({search, cursors: [undefined]});
      if (cursors.length === 1) reload();
      return;
    }
    setSearchParams(nextSearch);
  };

  const clearFilters = () => applyFilters(EMPTY_FILTERS);

  const nextCursor = state.status === "loaded" ? state.page.nextCursor : null;
  const showNext = () => {
    if (!nextCursor) return;
    setPaging({search, cursors: [...cursors, nextCursor]});
  };
  const showPrevious = () => {
    if (cursors.length < 2) return;
    setPaging({search, cursors: cursors.slice(0, -1)});
  };

  const renderTarget = (entry: AuditEntry) => {
    if (!entry.target) {
      return <span className="admin-audit__muted">—</span>;
    }
    const {type, name, deleted} = targetLabel(entry.target);
    return (
      <span className="admin-audit__target">
        {type && <span className="admin-audit__target-type">{type}</span>}
        <span className={classNames("admin-audit__target-name", {"admin-audit__target-name--deleted": deleted})}>{name}</span>
      </span>
    );
  };

  const renderRow = (entry: AuditEntry) => {
    const sentence = actionLabel(entry.action);
    const linkState: AuditLogLocationState = {listSearch: search};
    return (
      <tr key={entry.id}>
        <td className="admin-audit__time">
          <AuditTime iso={entry.occurredAt} />
        </td>
        <td>{actorLabel(entry.actor)}</td>
        <td>
          <span className="admin-audit__action">
            {sentence ? <span>{sentence}</span> : <code>{entry.action}</code>}
            {entry.outcome === "DENIED" && <AdminStatusBadge variant="danger">{t("Admin.AuditLog.Outcome.DENIED")}</AdminStatusBadge>}
          </span>
        </td>
        <td>{renderTarget(entry)}</td>
        <td>{entry.ticketRef ? <span className="admin-audit__reference">{entry.ticketRef}</span> : <span className="admin-audit__muted">—</span>}</td>
        <td className="admin-audit__details">
          <Link to={auditEntryPath(entry.id)} state={linkState} className="admin-audit__details-link">
            {t("Admin.AuditLog.details")}
          </Link>
        </td>
      </tr>
    );
  };

  const renderPagination = () => {
    const previousUnavailable = cursors.length < 2;
    const nextUnavailable = !nextCursor;
    const buttonClass = classNames("button", "button--secondary", "button--small", "admin-audit__page-button", getColorClassName(ADMIN_ACCENT_COLOR));
    return (
      <nav className="admin-audit__pagination" aria-label={t("Admin.AuditLog.Pages.label")}>
        {/* unavailable buttons stay focusable, so the focus isn't lost while the next page is loading */}
        <button type="button" className={buttonClass} aria-disabled={previousUnavailable || undefined} onClick={showPrevious}>
          {t("Admin.AuditLog.Pages.previous")}
        </button>
        <span className="admin-audit__page" aria-live="polite">
          {t("Admin.AuditLog.Pages.current", {page: cursors.length})}
        </span>
        <button type="button" className={buttonClass} aria-disabled={nextUnavailable || undefined} onClick={showNext}>
          {t("Admin.AuditLog.Pages.next")}
        </button>
      </nav>
    );
  };

  const renderContent = () => {
    switch (state.status) {
      case "rejected":
        // explained at the filters
        return null;
      case "loading":
        return (
          <>
            <AdminLoading />
            {cursors.length > 1 && renderPagination()}
          </>
        );
      case "error":
        return (
          <>
            <AdminLoadError message={t("Admin.AuditLog.loadError")} onRetry={reload} />
            {cursors.length > 1 && renderPagination()}
          </>
        );
      default:
        break;
    }

    const {entries} = state.page;
    if (entries.length === 0 && cursors.length === 1) {
      if (!hasFilters(filterQuery)) {
        return <p className="admin-audit__empty">{t("Admin.AuditLog.empty")}</p>;
      }
      return (
        <div className="admin-audit__empty">
          <p>{t("Admin.AuditLog.noMatches")}</p>
          <button type="button" className={classNames("button", "button--secondary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))} onClick={clearFilters}>
            {t("Admin.AuditLog.Filters.clear")}
          </button>
        </div>
      );
    }

    return (
      <>
        <AdminCard className="admin-audit__card">
          {/* only the table scrolls sideways on small screens, never the whole page; the links of the rows make it reachable by keyboard */}
          <div className="admin-audit__table-wrapper">
            <table className="admin-audit__table" aria-labelledby={HEADING_ID}>
              <thead>
                <tr>
                  <th scope="col">{t("Admin.AuditLog.Columns.time")}</th>
                  <th scope="col">{t("Admin.AuditLog.Columns.actor")}</th>
                  <th scope="col">{t("Admin.AuditLog.Columns.action")}</th>
                  <th scope="col">{t("Admin.AuditLog.Columns.target")}</th>
                  <th scope="col">{t("Admin.AuditLog.Columns.reference")}</th>
                  <th scope="col">
                    <span className="admin-visually-hidden">{t("Admin.AuditLog.Columns.details")}</span>
                  </th>
                </tr>
              </thead>
              <tbody>{entries.map(renderRow)}</tbody>
            </table>
          </div>
        </AdminCard>
        {renderPagination()}
      </>
    );
  };

  return (
    <AdminSection section="AuditLog">
      {retentionDays !== undefined && <p className="admin-section__hint admin-audit__retention">{t("Admin.AuditLog.retention", {count: retentionDays})}</p>}
      <AuditLogFilters values={values} errors={errors} rejected={state.status === "rejected"} onApply={applyFilters} onClear={clearFilters} />
      {renderContent()}
    </AdminSection>
  );
};
