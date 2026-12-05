import {useCallback, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useLocation, useParams} from "react-router";
import classNames from "classnames";
import {AdminUsersAPI} from "api/adminUsers";
import {AdminUserDetail, UserBoard} from "types/adminUsers";
import {getColorClassName} from "constants/colors";
import {ArrowLeftIcon, DuplicateIcon, FileJsonIcon, LockClosedIcon, TrashIcon} from "components/Icon";
import {AdminPageHeader} from "../../components/AdminPageHeader";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {ExportDialog} from "./ExportDialog";
import {CountList} from "./CountList";
import {ADMIN_BOARD_PAGE_AVAILABLE} from "./adminBoardPage";
import {
  ADMINISTRATORS_PATH,
  UNESCAPED,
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

// the shown page stays visible while another page is loading
type BoardsPage = {boards: UserBoard[]; nextCursor: string | null};
type BoardsState = {status: "loading"; shown?: BoardsPage} | ({status: "loaded"} & BoardsPage) | {status: "error"};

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
  // the list is focused once another page is shown, so the focus isn't lost with the button that was used
  const [focusList, setFocusList] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const loadRequest = useRef(0);
  const boardsRequest = useRef(0);
  const listRef = useRef<HTMLUListElement>(null);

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
    setBoards((previous) => ({status: "loading", shown: previous.status === "loaded" ? {boards: previous.boards, nextCursor: previous.nextCursor} : undefined}));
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

  useEffect(() => {
    if (focusList && boards.status === "loaded") {
      listRef.current?.focus();
      setFocusList(false);
    }
  }, [focusList, boards.status]);

  const changePage = (cursors: string[]) => {
    setPageCursors(cursors);
    setFocusList(true);
  };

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

  // the reason why the person can't be deleted here, shown as one hint below the actions
  const renderLockReason = (user: AdminUserDetail, reasonId: string) => {
    if (user.current) {
      return (
        <p id={reasonId} className="admin-users__lock-reason">
          {t("Admin.UsersData.Detail.yourAccount")} {t("Admin.UsersData.Detail.ownAccountReason")}
        </p>
      );
    }
    if (user.instanceRole === "ADMIN") {
      return (
        <p id={reasonId} className="admin-users__lock-reason">
          {t("Admin.UsersData.Detail.adminReason")}{" "}
          <Link to={ADMINISTRATORS_PATH} className="admin-users__inline-link">
            {t("Admin.UsersData.toAdministrators")}
          </Link>
        </p>
      );
    }
    return null;
  };

  const renderActions = (user: AdminUserDetail) => {
    const lockReasonId = `${ID}-lock-reason`;
    const locked = user.current || user.instanceRole === "ADMIN";
    // outlined: the final, filled button is on the deletion page
    const deleteClassName = classNames("button", "button--secondary", "button--with-icon", "button--icon-left", getColorClassName("planning-pink"));
    return (
      <div className="admin-users__actions">
        <div className="admin-users__action-buttons">
          <button
            type="button"
            className={classNames("button", "button--secondary", "button--with-icon", "button--icon-left", getColorClassName(ADMIN_ACCENT_COLOR))}
            onClick={() => setExportOpen(true)}
          >
            <FileJsonIcon aria-hidden />
            {t("Admin.UsersData.Detail.exportData")}
          </button>
          {locked ? (
            <button type="button" className={classNames(deleteClassName, "admin-users__locked-action")} aria-disabled="true" aria-describedby={lockReasonId}>
              <LockClosedIcon aria-hidden />
              {t("Admin.UsersData.Detail.deleteUser")}
            </button>
          ) : (
            <Link to={deleteUserPath(user.id)} state={deleteLinkState} className={classNames(deleteClassName, "admin-users__button-link")}>
              <TrashIcon aria-hidden />
              {t("Admin.UsersData.Detail.deleteUser")}
            </Link>
          )}
        </div>
        {renderLockReason(user, lockReasonId)}
      </div>
    );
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
        {ADMIN_BOARD_PAGE_AVAILABLE && (
          <Link to={adminBoardPath(board.id)} className="admin-users__link" aria-label={t("Admin.UsersData.Detail.openBoardLabel", {name, ...UNESCAPED})}>
            {t("Admin.UsersData.Search.openBoard")}
          </Link>
        )}
      </li>
    );
  };

  const renderBoards = () => {
    if (boards.status === "error") return <AdminLoadError message={t("Admin.UsersData.Detail.boardsLoadError")} onRetry={loadBoards} />;
    const page = boards.status === "loaded" ? boards : boards.shown;
    if (!page) return <AdminLoading />;
    const loading = boards.status === "loading";
    return (
      <>
        {page.boards.length === 0 ? (
          <p className="admin-users__empty admin-users__card-text">{t("Admin.UsersData.Detail.noBoards")}</p>
        ) : (
          <ul ref={listRef} tabIndex={-1} className="admin-users__list" aria-label={t("Admin.UsersData.Detail.boards")} aria-busy={loading || undefined}>
            {page.boards.map(renderBoard)}
          </ul>
        )}
        {(pageCursors.length > 0 || page.nextCursor) && (
          <div className="admin-users__pagination">
            {pageCursors.length > 0 && (
              <button type="button" className="admin-users__text-button" disabled={loading} onClick={() => changePage(pageCursors.slice(0, -1))}>
                {t("Admin.UsersData.Detail.previousPage")}
              </button>
            )}
            {page.nextCursor && (
              <button type="button" className="admin-users__text-button" disabled={loading} onClick={() => changePage([...pageCursors, page.nextCursor!])}>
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
      <div className="admin-users__facts">
        <p className="admin-users__meta">
          <span>{accountLabel(user.accountType)}</span>{" "}
          {user.identities.map((identity) => (
            <span key={`${identity.providerType}-${identity.providerName}-${identity.subjectHint}`}>
              {t("Admin.UsersData.Detail.identity", {hint: [identity.providerName ?? accountLabel(identity.providerType), identity.subjectHint].join(" "), ...UNESCAPED})}
            </span>
          ))}{" "}
          <span>{t("Admin.UsersData.Detail.created", {date: formatDate(user.createdAt), ...UNESCAPED})}</span>
        </p>
        <p className="admin-users__id">
          <span className="admin-users__id-value" title={user.id}>
            {t("Admin.UsersData.Detail.userId", {id: shortUserId(user.id), ...UNESCAPED})}
          </span>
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
