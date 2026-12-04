import {useCallback, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useLocation} from "react-router";
import classNames from "classnames";
import {API} from "api";
import {ApiError} from "api/apiError";
import {InstanceAdminDto} from "store/features/instanceSettings/types";
import {getColorClassName} from "constants/colors";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {LockClosedIcon, PlusIcon} from "components/Icon";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {ADD_ADMINISTRATOR_PATH, AdministratorsLocationState, useAccountTypeLabel} from "./adminUsers";

type LoadStatus = "loading" | "loaded" | "error";

// element to focus once the list shows the current state
type PendingFocus = {rowId: string} | "heading" | null;

// id of the page heading, set by the section
const HEADING_ID = "admin-section-Administrators";

const rowId = (adminId: string) => `admin-administrator-${adminId}`;

/**
 * List of the instance administrators. The own account and the last administrator can't be removed (locked with the reason);
 * every other administrator is removed after a confirmation. Rejections of the server are explained in the row of the administrator.
 */
export const AdministratorList = () => {
  const {t} = useTranslation();
  const announce = useAdminAnnounce();
  const accountTypeLabel = useAccountTypeLabel();
  const location = useLocation();

  const [status, setStatus] = useState<LoadStatus>("loading");
  const [admins, setAdmins] = useState<InstanceAdminDto[]>([]);
  // explanations of failed removals by administrator id; kept when the list is loaded again
  const [rowErrors, setRowErrors] = useState<Record<string, string>>({});
  const [notice, setNotice] = useState<string>();
  const [adminToRemove, setAdminToRemove] = useState<InstanceAdminDto | null>(null);
  const [removing, setRemoving] = useState<string[]>([]);
  // guards against a second request before the state is updated, e.g. on a double click
  const removingRef = useRef(new Set<string>());
  // the row of a just added administrator is focused once it is shown
  const [pendingFocus, setPendingFocus] = useState<PendingFocus>(() => {
    const focusAdminId = (location.state as AdministratorsLocationState | null)?.focusAdminId;
    return focusAdminId ? {rowId: focusAdminId} : null;
  });
  const loadRequest = useRef(0);

  // a silent load updates the shown list without a loading state and keeps it on errors
  const load = useCallback((silent = false) => {
    loadRequest.current += 1;
    const request = loadRequest.current;
    if (!silent) {
      setStatus("loading");
    }
    API.getInstanceAdmins()
      .then((response) => {
        if (request !== loadRequest.current) return;
        setAdmins(response.admins);
        setStatus("loaded");
      })
      .catch(() => {
        if (request !== loadRequest.current || silent) return;
        setStatus("error");
      });
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    if (!pendingFocus || status !== "loaded") return;
    const target = document.getElementById(pendingFocus === "heading" ? HEADING_ID : rowId(pendingFocus.rowId));
    if (target) {
      target.focus();
      setPendingFocus(null);
    }
  }, [pendingFocus, status, admins]);

  const lockedReasonOf = (admin: InstanceAdminDto) => {
    if (admins.length === 1) return t("Admin.Administrators.lastReason");
    if (admin.current) return t("Admin.Administrators.selfReason");
    return undefined;
  };

  const remove = (admin: InstanceAdminDto) => {
    setAdminToRemove(null);
    if (removingRef.current.has(admin.id)) return;
    removingRef.current.add(admin.id);
    setRemoving((current) => [...current, admin.id]);
    setRowErrors(({[admin.id]: _previous, ...others}) => others);
    setNotice(undefined);

    const index = admins.findIndex((candidate) => candidate.id === admin.id);
    const nextAdmin = admins[index + 1];
    const dropAdmin = () => setAdmins((current) => current.filter((candidate) => candidate.id !== admin.id));

    API.removeInstanceAdmin(admin.id)
      .then(() => {
        dropAdmin();
        announce(t("Admin.Administrators.removed", {name: admin.name}));
        setPendingFocus(nextAdmin ? {rowId: nextAdmin.id} : "heading");
        load(true);
      })
      .catch((error: unknown) => {
        const code = error instanceof ApiError ? error.code : undefined;
        if (code === "NOT_AN_ADMIN" || code === "USER_NOT_FOUND") {
          const message = t("Admin.Administrators.notAnAdmin", {name: admin.name});
          dropAdmin();
          setNotice(message);
          announce(message);
          setPendingFocus(nextAdmin ? {rowId: nextAdmin.id} : "heading");
        } else {
          let message = t("Admin.Administrators.removeFailed", {name: admin.name});
          if (code === "LAST_ADMIN") message = t("Admin.Administrators.lastReason");
          if (code === "SELF_DEMOTION") message = t("Admin.Administrators.selfReason");
          setRowErrors((current) => ({...current, [admin.id]: message}));
          announce(message);
        }
        // the server knows a different state than the one shown
        if (code) {
          load(true);
        }
      })
      .finally(() => {
        removingRef.current.delete(admin.id);
        setRemoving((current) => current.filter((id) => id !== admin.id));
      });
  };

  const renderRow = (admin: InstanceAdminDto) => {
    const lockedReason = lockedReasonOf(admin);
    const busy = removing.includes(admin.id);
    const error = rowErrors[admin.id];
    // the reason of a lock is shown once, even if the server rejected the removal with the same reason
    const shownError = error && error !== lockedReason ? error : undefined;
    const reasonId = `${rowId(admin.id)}-reason`;
    const errorId = `${rowId(admin.id)}-error`;
    const describedBy = [lockedReason && reasonId, shownError && errorId].filter(Boolean).join(" ") || undefined;

    return (
      <li key={admin.id} id={rowId(admin.id)} className="admin-administrators__row" tabIndex={-1}>
        <div className="admin-administrators__main">
          <div className="admin-administrators__person">
            <span className="admin-administrators__name">{admin.name}</span>
            <span className="admin-administrators__account-type">{accountTypeLabel(admin.accountType)}</span>
          </div>
          {admin.current && <AdminStatusBadge>{t("Admin.Administrators.you")}</AdminStatusBadge>}
          <button
            type="button"
            className={classNames("admin-administrators__remove", {"admin-administrators__remove--locked": !!lockedReason})}
            aria-label={t("Admin.Administrators.removeLabel", {name: admin.name})}
            aria-disabled={lockedReason || busy ? true : undefined}
            aria-busy={busy || undefined}
            aria-describedby={describedBy}
            onClick={() => {
              if (lockedReason || busy) return;
              setAdminToRemove(admin);
            }}
          >
            {lockedReason && <LockClosedIcon className="admin-administrators__inline-icon" aria-hidden />}
            {busy ? t("Admin.Administrators.removing") : t("Admin.Administrators.remove")}
          </button>
        </div>
        {lockedReason && (
          <p id={reasonId} className="admin-administrators__reason">
            {lockedReason}
          </p>
        )}
        {shownError && (
          <p id={errorId} className="admin-administrators__error">
            {shownError}
          </p>
        )}
      </li>
    );
  };

  const renderContent = () => {
    if (status === "error") {
      return <AdminLoadError message={t("Admin.Administrators.loadError")} onRetry={() => load()} />;
    }
    if (status === "loading") {
      return <AdminLoading />;
    }
    return (
      <>
        {notice && <p className="admin-administrators__notice">{notice}</p>}
        {admins.length === 0 ? (
          <p className="admin-section__hint">{t("Admin.Administrators.empty")}</p>
        ) : (
          <div>
            <p className="admin-section__hint">{t("Admin.Administrators.count", {count: admins.length})}</p>
            <AdminCard>
              <ul className="admin-administrators__list" aria-label={t("Admin.Administrators.title")}>
                {admins.map(renderRow)}
              </ul>
            </AdminCard>
          </div>
        )}
        <p className="admin-administrators__emergency">
          {t("Admin.Administrators.emergencyAccess")} <code>scrumlr admin grant &lt;user-id&gt;</code>
        </p>
      </>
    );
  };

  return (
    <AdminSection
      section="Administrators"
      actions={
        <Link
          to={ADD_ADMINISTRATOR_PATH}
          className={classNames("button", "button--primary", "button--with-icon", "button--icon-left", "admin-administrators__add", getColorClassName(ADMIN_ACCENT_COLOR))}
        >
          <PlusIcon aria-hidden />
          {t("Admin.Administrators.add")}
        </Link>
      }
    >
      {renderContent()}
      {adminToRemove && (
        <ConfirmationDialog
          title={t("Admin.Administrators.confirmRemoveTitle", {name: adminToRemove.name})}
          text={t("Admin.Administrators.confirmRemoveText", {name: adminToRemove.name})}
          onAccept={() => remove(adminToRemove)}
          onAcceptLabel={t("Admin.Administrators.removeAccept")}
          onDecline={() => setAdminToRemove(null)}
          onDeclineLabel={t("Admin.Administrators.cancel")}
          variant="danger"
          initialFocus="decline"
        />
      )}
    </AdminSection>
  );
};
