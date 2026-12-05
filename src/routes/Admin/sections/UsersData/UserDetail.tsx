import {useCallback, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useLocation, useParams} from "react-router";
import classNames from "classnames";
import {AdminUsersAPI} from "api/adminUsers";
import {AdminUserDetail, UserBoard} from "types/adminUsers";
import {getColorClassName} from "constants/colors";
import {ArrowLeftIcon, DuplicateIcon, FileJsonIcon, InfoIcon, LockClosedIcon, TrashIcon} from "components/Icon";
import {AdminPageHeader} from "../../components/AdminPageHeader";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {ExportDialog} from "./ExportDialog";
import {CountList} from "./CountList";
import {
  ADMINISTRATORS_PATH,
  USERS_DATA_PATH,
  UsersDataLocationState,
  adminBoardPath,
  deleteUserPath,
  errorCodeOf,
  sharedNameOf,
  shortUserId,
  useUsersDataTexts,
} from "./usersDataModel";

type LoadState = {status: "loading"} | {status: "loaded"; user: AdminUserDetail} | {status: "notFound"} | {status: "error"};

type BoardsState = {status: "loading"} | {status: "loaded"; boards: UserBoard[]; nextCursor: string | null} | {status: "error"};

// an address with an id that is no user id is explained like an unknown account
const NOT_FOUND_CODES = ["USER_NOT_FOUND", "INVALID_ID"];

const BOARDS_PAGE_SIZE = 20;

const ID = "admin-user-detail";

/**
 * Page of a person: name, sign-in, creation date and id, the numbers of the data held (never contents), the boards
 * with the role of the person and the actions to export the data and to delete the person.
 * Deleting the own account or an administrator is locked with the reason.
 */
export const UserDetail = () => {
  const {t} = useTranslation();
  const {id = ""} = useParams();
  const location = useLocation();
  const announce = useAdminAnnounce();
  const {formatDate, accountLabel, roleLabel} = useUsersDataTexts();

  const [state, setState] = useState<LoadState>({status: "loading"});
  const [boards, setBoards] = useState<BoardsState>({status: "loading"});
  // cursors of the pages after the first up to the shown page
  const [pageCursors, setPageCursors] = useState<string[]>([]);
  const [exportOpen, setExportOpen] = useState(false);
  const loadRequest = useRef(0);
  const boardsRequest = useRef(0);

  const deleteLinkState: UsersDataLocationState = {sharedName: sharedNameOf(location.state)};

  const load = useCallback(() => {
    loadRequest.current += 1;
    const request = loadRequest.current;
    setState({status: "loading"});
    AdminUsersAPI.getUser(id)
      .then((user) => {
        if (request !== loadRequest.current) return;
        setState({status: "loaded", user});
      })
      .catch((error: unknown) => {
        if (request !== loadRequest.current) return;
        setState({status: NOT_FOUND_CODES.includes(errorCodeOf(error) ?? "") ? "notFound" : "error"});
      });
  }, [id]);

  useEffect(() => {
    load();
  }, [load]);

  const userLoaded = state.status === "loaded";
  const cursor = pageCursors[pageCursors.length - 1];

  const loadBoards = useCallback(() => {
    boardsRequest.current += 1;
    const request = boardsRequest.current;
    setBoards({status: "loading"});
    // the page may already be left when this runs
    Promise.resolve()
      .then(() => AdminUsersAPI.getUserBoards(id, {cursor, limit: BOARDS_PAGE_SIZE}))
      .then((page) => {
        if (request !== boardsRequest.current) return;
        setBoards({status: "loaded", boards: page.boards, nextCursor: page.nextCursor});
      })
      .catch(() => {
        if (request !== boardsRequest.current) return;
        setBoards({status: "error"});
      });
  }, [id, cursor]);

  useEffect(() => {
    if (userLoaded) {
      loadBoards();
    }
  }, [userLoaded, loadBoards]);

  const copyId = (userId: string) => {
    const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
    if (!clipboard) {
      announce(t("Admin.UsersData.copyFailed"));
      return;
    }
    clipboard.writeText(userId).then(
      () => announce(t("Admin.UsersData.userIdCopied")),
      () => announce(t("Admin.UsersData.copyFailed"))
    );
  };

  const renderActions = (user: AdminUserDetail) => {
    const lockReasonId = `${ID}-lock-reason`;
    const locked = user.current || user.instanceRole === "ADMIN";
    return (
      <>
        <button
          type="button"
          className={classNames("button", "button--secondary", "button--with-icon", "button--icon-left", getColorClassName(ADMIN_ACCENT_COLOR))}
          onClick={() => setExportOpen(true)}
        >
          <FileJsonIcon aria-hidden />
          {t("Admin.UsersData.Detail.exportData")}
        </button>
        {locked ? (
          <button
            type="button"
            className={classNames("button", "button--secondary", "button--with-icon", "button--icon-left", "admin-users__locked-action", getColorClassName("planning-pink"))}
            aria-disabled="true"
            aria-describedby={lockReasonId}
          >
            <LockClosedIcon aria-hidden />
            {t("Admin.UsersData.Detail.deleteUser")}
          </button>
        ) : (
          <Link
            to={deleteUserPath(user.id)}
            state={deleteLinkState}
            className={classNames("button", "button--primary", "button--with-icon", "button--icon-left", "admin-users__button-link", getColorClassName("planning-pink"))}
          >
            <TrashIcon aria-hidden />
            {t("Admin.UsersData.Detail.deleteUser")}
          </Link>
        )}
      </>
    );
  };

  const renderLockReason = (user: AdminUserDetail) => {
    const lockReasonId = `${ID}-lock-reason`;
    if (user.current) {
      return (
        <p id={lockReasonId} className="admin-users__lock-reason">
          {t("Admin.UsersData.Detail.ownAccountReason")}
        </p>
      );
    }
    if (user.instanceRole === "ADMIN") {
      return (
        <p id={lockReasonId} className="admin-users__lock-reason">
          {t("Admin.UsersData.Detail.adminReason")}{" "}
          <Link to={ADMINISTRATORS_PATH} className="admin-users__inline-link">
            {t("Admin.UsersData.toAdministrators")}
          </Link>
        </p>
      );
    }
    return null;
  };

  const renderBoard = (board: UserBoard) => {
    const name = board.name ?? t("Admin.UsersData.Detail.unnamedBoard");
    return (
      <li key={board.id} className="admin-users__row">
        <div className="admin-users__person">
          <span className={classNames("admin-users__name", {"admin-users__name--unnamed": !board.name})}>{name}</span>
          <span className="admin-users__meta">
            <span className="admin-users__role">{roleLabel(board.role)}</span> <span>{t("Admin.UsersData.Count.participants", {count: board.participantCount})}</span>
          </span>
        </div>{" "}
        {board.soleOwner && <AdminStatusBadge variant="warning">{t("Admin.UsersData.Detail.onlyOwner")}</AdminStatusBadge>}{" "}
        <Link to={adminBoardPath(board.id)} className="admin-users__link" aria-label={t("Admin.UsersData.Detail.openBoardLabel", {name})}>
          {t("Admin.UsersData.Search.openBoard")}
        </Link>
      </li>
    );
  };

  const renderBoards = () => {
    if (boards.status === "loading") return <AdminLoading />;
    if (boards.status === "error") return <AdminLoadError message={t("Admin.UsersData.Detail.boardsLoadError")} onRetry={loadBoards} />;
    return (
      <>
        {boards.boards.length === 0 ? (
          <p className="admin-users__empty admin-users__card-text">{t("Admin.UsersData.Detail.noBoards")}</p>
        ) : (
          <ul className="admin-users__list" aria-label={t("Admin.UsersData.Detail.boards")}>
            {boards.boards.map(renderBoard)}
          </ul>
        )}
        {(pageCursors.length > 0 || boards.nextCursor) && (
          <div className="admin-users__pagination">
            {pageCursors.length > 0 && (
              <button type="button" className="admin-users__text-button" onClick={() => setPageCursors((current) => current.slice(0, -1))}>
                {t("Admin.UsersData.Detail.previousPage")}
              </button>
            )}
            {boards.nextCursor && (
              <button type="button" className="admin-users__text-button" onClick={() => setPageCursors((current) => [...current, boards.nextCursor!])}>
                {t("Admin.UsersData.Detail.nextPage")}
              </button>
            )}
          </div>
        )}
      </>
    );
  };

  const renderUser = (user: AdminUserDetail) => (
    <>
      {user.current && (
        <p className="admin-section__info">
          <InfoIcon aria-hidden />
          <span>{t("Admin.UsersData.Detail.yourAccount")}</span>
        </p>
      )}
      {renderLockReason(user)}
      <div className="admin-users__facts">
        <p className="admin-users__meta">
          <span>{accountLabel(user.accountType)}</span>{" "}
          {user.identities.map((identity) => (
            <span key={`${identity.providerType}-${identity.providerName}-${identity.subjectHint}`}>
              {t("Admin.UsersData.Detail.identity", {hint: [identity.providerName ?? accountLabel(identity.providerType), identity.subjectHint].join(" ")})}
            </span>
          ))}{" "}
          <span>{t("Admin.UsersData.Detail.created", {date: formatDate(user.createdAt)})}</span>
        </p>
        <p className="admin-users__id">
          <span title={user.id}>{t("Admin.UsersData.Detail.userId", {id: shortUserId(user.id)})}</span>
          <button type="button" className="admin-users__text-button" onClick={() => copyId(user.id)}>
            <DuplicateIcon aria-hidden />
            {t("Admin.UsersData.copyUserId")}
          </button>
        </p>
      </div>
      <AdminCard title={t("Admin.UsersData.Detail.dataHeld")} description={t("Admin.UsersData.Detail.dataHeldDescription")} titleId={`${ID}-data`}>
        <CountList
          items={[
            t("Admin.UsersData.Count.boards", {count: user.boardCount}),
            t("Admin.UsersData.Count.notes", {count: user.counts.notes}),
            t("Admin.UsersData.Count.votes", {count: user.counts.votes}),
            t("Admin.UsersData.Count.reactions", {count: user.counts.reactions}),
            t("Admin.UsersData.Count.templates", {count: user.counts.templates}),
          ]}
        />
      </AdminCard>
      <AdminCard title={t("Admin.UsersData.Detail.boards")} titleId={`${ID}-boards`}>
        {renderBoards()}
      </AdminCard>
      {exportOpen && <ExportDialog user={user} onClose={() => setExportOpen(false)} />}
    </>
  );

  const renderContent = () => {
    switch (state.status) {
      case "loading":
        return <AdminLoading />;
      case "notFound":
        return (
          <div className="admin-users__empty">
            <p>{t("Admin.UsersData.notFound")}</p>
            <Link to={USERS_DATA_PATH} className="admin-users__back">
              <ArrowLeftIcon aria-hidden />
              {t("Admin.UsersData.backToSearch")}
            </Link>
          </div>
        );
      case "error":
        return <AdminLoadError message={t("Admin.UsersData.Detail.loadError")} onRetry={load} />;
      default:
        return renderUser(state.user);
    }
  };

  const user = state.status === "loaded" ? state.user : undefined;

  return (
    <section className="admin-section admin-users" aria-labelledby={`${ID}-title`}>
      <AdminPageHeader title={user?.name ?? t("Admin.UsersData.personCrumb")} titleId={`${ID}-title`} actions={user && renderActions(user)} />
      <div className="admin-section__content">{renderContent()}</div>
    </section>
  );
};
