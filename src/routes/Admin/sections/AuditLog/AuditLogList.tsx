import {useCallback, useEffect, useMemo, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useLocation, useSearchParams} from "react-router";
import classNames from "classnames";
import {AdminAuditAPI} from "api/adminAudit";
import {ApiError} from "api/apiError";
import {AuditEntry, AuditLogPage, AuditLogQuery} from "types/adminAudit";
import {getColorClassName} from "constants/colors";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {AuditLogFilters} from "./AuditLogFilters";
import {AuditTime} from "./AuditTime";
import {auditEntryPath, AuditFilterValues, AuditLogListState, AuditLogLocationState, EMPTY_FILTERS, hasFilters, parseSearch, toSearch, useAuditTexts} from "./auditLogModel";

type LoadStatus = "loading" | "loaded" | "error" | "rejected";

// codes of a rejected filter, explained at the filters instead of as a load error
const FILTER_ERROR_CODES = ["INVALID_FILTER", "INVALID_ID"];

// id of the page heading, set by the section
const HEADING_ID = "admin-section-AuditLog";

/**
 * List of the audit log, newest first, filtered by the query of the address (so it can be shared and the back button works)
 * and loaded page by page with the cursors of the server. The cursors of the pages before are remembered for "Previous page"
 * in the state of the address, so the same page is shown again when returning from an entry (link or back button).
 * While another page is loading, the shown entries stay (marked as busy), so the focus stays where it is.
 */
export const AuditLogList = () => {
  const {t} = useTranslation();
  const announce = useAdminAnnounce();
  const {actorLabel, actionLabel, targetLabel} = useAuditTexts();
  const location = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const search = searchParams.toString();
  const {values, query: filterQuery, errors} = useMemo(() => parseSearch(new URLSearchParams(search)), [search]);
  // invalid filters of the address are explained at the filters; loading without them would show entries that don't match the address
  const invalidAddress = Object.keys(errors).length > 0;

  // cursors of the pages after the first up to the shown one; they belong to the filters they were loaded with
  const paging = (location.state as AuditLogListState | null)?.paging;
  const laterCursors = useMemo(() => (paging && paging.search === search ? paging.cursors : []), [paging, search]);
  const cursor = laterCursors[laterCursors.length - 1];
  const pageNumber = laterCursors.length + 1;
  const setLaterCursors = (next: string[]) => {
    const state: AuditLogListState = {paging: {search, cursors: next}};
    setSearchParams(new URLSearchParams(search), {replace: true, state});
  };

  const [status, setStatus] = useState<LoadStatus>("loading");
  // the last loaded page; shown while the next one is loading
  const [page, setPage] = useState<AuditLogPage>();
  const [retentionDays, setRetentionDays] = useState<number>();
  const [reloads, setReloads] = useState(0);
  // answers of earlier requests are ignored, e.g. of filters that were changed while loading
  const loadRequest = useRef(0);

  const query = useMemo<AuditLogQuery>(() => (cursor ? {...filterQuery, cursor} : filterQuery), [filterQuery, cursor]);

  useEffect(() => {
    loadRequest.current += 1;
    const request = loadRequest.current;
    if (invalidAddress) {
      setStatus("rejected");
      return;
    }
    setStatus("loading");
    AdminAuditAPI.getAuditLog(query)
      .then((loaded) => {
        if (request !== loadRequest.current) return;
        setPage(loaded);
        setStatus("loaded");
        setRetentionDays(loaded.retentionDays);
        if (loaded.entries.length > 0) {
          announce(t("Admin.AuditLog.Announce.results", {count: loaded.entries.length, page: pageNumber}));
        } else {
          announce(t(hasFilters(query) ? "Admin.AuditLog.Announce.noMatches" : "Admin.AuditLog.Announce.empty"));
        }
      })
      .catch((error: unknown) => {
        if (request !== loadRequest.current) return;
        const rejected = error instanceof ApiError && error.status === 400 && FILTER_ERROR_CODES.includes(error.code ?? "");
        setStatus(rejected ? "rejected" : "error");
        if (!rejected) announce(t("Admin.AuditLog.Announce.loadError"));
      });
    // the page number belongs to the query (cursor), so it is no reason of its own to load again
  }, [query, invalidAddress, reloads]);

  const reload = useCallback(() => setReloads((count) => count + 1), []);

  const applyFilters = (next: AuditFilterValues) => {
    const nextSearch = toSearch(next);
    if (nextSearch.toString() === search) {
      // the same filters again start at the first page
      if (laterCursors.length > 0) setLaterCursors([]);
      else reload();
      return;
    }
    setSearchParams(nextSearch);
  };

  const clearFilters = () => applyFilters(EMPTY_FILTERS);

  const nextCursor = status === "loaded" ? page?.nextCursor : null;
  const showNext = () => {
    if (!nextCursor) return;
    setLaterCursors([...laterCursors, nextCursor]);
  };
  const showPrevious = () => {
    if (laterCursors.length === 0) return;
    setLaterCursors(laterCursors.slice(0, -1));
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
    const linkState: AuditLogLocationState = {listSearch: search, listCursors: laterCursors};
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
    const previousUnavailable = laterCursors.length === 0;
    const nextUnavailable = !nextCursor;
    const buttonClass = classNames("button", "button--secondary", "button--small", "admin-audit__page-button", getColorClassName(ADMIN_ACCENT_COLOR));
    return (
      <nav className="admin-audit__pagination" aria-label={t("Admin.AuditLog.Pages.label")}>
        {/* unavailable buttons stay focusable, so the focus isn't lost while the next page is loading */}
        <button type="button" className={buttonClass} aria-disabled={previousUnavailable || undefined} onClick={showPrevious}>
          {t("Admin.AuditLog.Pages.previous")}
        </button>
        <span className="admin-audit__page">{t("Admin.AuditLog.Pages.current", {page: pageNumber})}</span>
        <button type="button" className={buttonClass} aria-disabled={nextUnavailable || undefined} onClick={showNext}>
          {t("Admin.AuditLog.Pages.next")}
        </button>
      </nav>
    );
  };

  const renderContent = () => {
    const busy = status === "loading";
    switch (status) {
      case "rejected":
        // explained at the filters
        return null;
      case "error":
        return (
          <>
            <AdminLoadError message={t("Admin.AuditLog.loadError")} onRetry={reload} />
            {pageNumber > 1 && renderPagination()}
          </>
        );
      default:
        break;
    }

    // the first load, or nothing shown that could stay while loading
    if (!page || (busy && page.entries.length === 0)) {
      return (
        <>
          <AdminLoading />
          {pageNumber > 1 && renderPagination()}
        </>
      );
    }

    const {entries} = page;
    if (entries.length === 0 && pageNumber === 1) {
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
        <AdminCard className={classNames("admin-audit__card", {"admin-audit__card--busy": busy})}>
          {/* only the table scrolls sideways on small screens, never the whole page; the links of the rows make it reachable by keyboard */}
          <div className="admin-audit__table-wrapper" aria-busy={busy || undefined}>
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
      <AuditLogFilters values={values} errors={errors} rejected={status === "rejected"} onApply={applyFilters} onClear={clearFilters} />
      {renderContent()}
    </AdminSection>
  );
};
