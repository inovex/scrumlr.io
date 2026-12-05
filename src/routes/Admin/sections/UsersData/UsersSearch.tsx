import {FormEvent, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useNavigate} from "react-router";
import classNames from "classnames";
import {AdminUsersAPI} from "api/adminUsers";
import {UserSearchHit, UserSearchResult} from "types/adminUsers";
import {getColorClassName} from "constants/colors";
import {InfoIcon, SearchIcon, WarningIcon} from "components/Icon";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {UsersDataLocationState, adminBoardPath, errorCodeOf, userDetailPath, useUsersDataTexts} from "./usersDataModel";

// a name is searched by its beginning and needs at least this many characters; ids, links and `sub:` don't
const MIN_NAME_LENGTH = 3;

type SearchState =
  | {status: "idle"}
  | {status: "searching"; query: string}
  | {status: "found"; query: string; result: UserSearchResult}
  | {status: "tooShort"}
  | {status: "invalid"}
  | {status: "failed"; query: string};

const ID = "admin-users-search";

const isNameSearch = (query: string) => !query.toLowerCase().startsWith("sub:") && !query.includes("/");

const normalizedName = (name: string) => name.trim().toLocaleLowerCase();

/**
 * Search for people by user id, beginning of the name, account id of the sign-in provider (`sub:`) or board link.
 * There is no list of all people. A match by user id opens the person right away; names may be shared, so
 * people found by name are listed with what tells them apart.
 */
export const UsersSearch = () => {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const announce = useAdminAnnounce();
  const {formatDate, accountLabel} = useUsersDataTexts();

  const [input, setInput] = useState("");
  const [state, setState] = useState<SearchState>({status: "idle"});
  // answers of earlier searches are ignored
  const searchRequest = useRef(0);

  const search = (query: string) => {
    searchRequest.current += 1;
    const request = searchRequest.current;
    setState({status: "searching", query});
    AdminUsersAPI.searchUsers(query)
      .then((result) => {
        if (request !== searchRequest.current) return;
        const [onlyUser] = result.users;
        if (result.users.length === 1 && onlyUser.matchedBy === "id") {
          navigate(userDetailPath(onlyUser.id));
          return;
        }
        setState({status: "found", query, result});
        // other outcomes are shown in a status or alert of their own
        if (result.users.length > 0) {
          announce(t("Admin.UsersData.Search.matches", {count: result.users.length}));
        }
      })
      .catch((error: unknown) => {
        if (request !== searchRequest.current) return;
        const code = errorCodeOf(error);
        if (code === "QUERY_TOO_SHORT") {
          setState({status: "tooShort"});
        } else if (code === "INVALID_QUERY") {
          setState({status: "invalid"});
        } else {
          setState({status: "failed", query});
        }
      });
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    const query = input.trim();
    if (!query) return;
    if (isNameSearch(query) && query.length < MIN_NAME_LENGTH) {
      // an earlier search that is still running doesn't replace the hint
      searchRequest.current += 1;
      setState({status: "tooShort"});
      return;
    }
    search(query);
  };

  const fieldError = state.status === "tooShort" ? t("Admin.UsersData.Search.tooShort") : state.status === "invalid" ? t("Admin.UsersData.Search.invalidQuery") : undefined;

  const renderHit = (hit: UserSearchHit, sharedName: boolean | undefined) => {
    const linkState: UsersDataLocationState = {sharedName};
    return (
      <li key={hit.id} className="admin-users__row">
        <div className="admin-users__person">
          <span className="admin-users__name">{hit.name}</span>
          <span className="admin-users__meta">
            <span>{accountLabel(hit.accountType)}</span> {hit.providerName && <code className="admin-users__provider">{hit.providerName}</code>}{" "}
            <span>{t("Admin.UsersData.Search.created", {date: formatDate(hit.createdAt, {month: "short", year: "numeric"})})}</span>{" "}
            <span>{t("Admin.UsersData.Count.boards", {count: hit.boardCount})}</span>
          </span>
        </div>{" "}
        <AdminStatusBadge>{t(`Admin.UsersData.Search.MatchedBy.${hit.matchedBy}`)}</AdminStatusBadge>{" "}
        <Link to={userDetailPath(hit.id)} state={linkState} className="admin-users__link" aria-label={t("Admin.UsersData.Search.openLabel", {name: hit.name})}>
          {t("Admin.UsersData.Search.open")}
        </Link>
      </li>
    );
  };

  const renderResult = (query: string, {users, boardMatch, truncated}: UserSearchResult) => {
    const namesakes = new Map<string, number>();
    users.forEach((user) => namesakes.set(normalizedName(user.name), (namesakes.get(normalizedName(user.name)) ?? 0) + 1));
    const ambiguous = [...namesakes.values()].some((count) => count > 1);
    // without all matches it's unknown whether a person shares the name with someone not shown
    const sharedNameOf = (user: UserSearchHit) => ((namesakes.get(normalizedName(user.name)) ?? 0) > 1 ? true : truncated ? undefined : false);

    return (
      <>
        {boardMatch && (
          <p className="admin-section__info" role="status">
            <InfoIcon aria-hidden />
            <span>
              {boardMatch.name ? t("Admin.UsersData.Search.boardId", {name: boardMatch.name}) : t("Admin.UsersData.Search.boardIdUnnamed")}{" "}
              <Link to={adminBoardPath(boardMatch.id)} className="admin-users__inline-link">
                {t("Admin.UsersData.Search.openBoard")}
              </Link>
            </span>
          </p>
        )}
        {ambiguous && (
          <div className="admin-users__warning" role="status">
            <WarningIcon className="admin-users__warning-icon" aria-hidden />
            <p>{t("Admin.UsersData.Search.ambiguous")}</p>
          </div>
        )}
        {users.length === 0 && !boardMatch && (
          <p className="admin-users__empty" role="status">
            {t("Admin.UsersData.Search.noMatches", {query})}
          </p>
        )}
        {users.length > 0 && (
          <AdminCard title={t("Admin.UsersData.Search.matches", {count: users.length})} titleId={`${ID}-matches`}>
            <ul className="admin-users__list" aria-label={t("Admin.UsersData.Search.listLabel")}>
              {users.map((user) => renderHit(user, sharedNameOf(user)))}
            </ul>
          </AdminCard>
        )}
        {truncated && <p className="admin-section__hint">{t("Admin.UsersData.Search.truncated")}</p>}
      </>
    );
  };

  const renderState = () => {
    switch (state.status) {
      case "searching":
        return <AdminLoading />;
      case "failed":
        return <AdminLoadError message={t("Admin.UsersData.Search.failed")} onRetry={() => search(state.query)} />;
      case "found":
        return renderResult(state.query, state.result);
      default:
        return null;
    }
  };

  return (
    <AdminSection section="UsersData">
      <form role="search" className="admin-users__search" onSubmit={onSubmit} aria-labelledby={`${ID}-label`}>
        <label id={`${ID}-label`} htmlFor={`${ID}-field`} className="admin-users__label">
          {t("Admin.UsersData.Search.label")}
        </label>
        <div className="admin-users__field-row">
          <input
            id={`${ID}-field`}
            type="search"
            className="admin-users__input"
            value={input}
            onChange={(event) => setInput(event.target.value)}
            placeholder={t("Admin.UsersData.Search.placeholder")}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={fieldError ? true : undefined}
            aria-describedby={classNames({[`${ID}-error`]: fieldError}, `${ID}-no-email`, `${ID}-subject`)}
          />
          <button type="submit" className={classNames("button", "button--primary", "button--with-icon", "button--icon-left", getColorClassName(ADMIN_ACCENT_COLOR))}>
            <SearchIcon aria-hidden />
            {t("Admin.UsersData.Search.submit")}
          </button>
        </div>
        {fieldError && (
          <p id={`${ID}-error`} className="admin-users__field-error" role="alert">
            {fieldError}
          </p>
        )}
        <p id={`${ID}-no-email`} className="admin-section__info">
          <InfoIcon aria-hidden />
          <span>{t("Admin.UsersData.Search.noEmail")}</span>
        </p>
        <p id={`${ID}-subject`} className="admin-users__hint">
          {t("Admin.UsersData.Search.subjectHint")}
        </p>
      </form>
      {renderState()}
    </AdminSection>
  );
};
