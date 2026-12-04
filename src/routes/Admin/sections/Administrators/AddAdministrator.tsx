import {ChangeEvent, FormEvent, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useNavigate} from "react-router";
import classNames from "classnames";
import {API} from "api";
import {ApiError} from "api/apiError";
import {AdminUserPreviewDto} from "store/features/instanceSettings/types";
import {ACCOUNT_TYPE_ANONYMOUS} from "store/features/auth/types";
import {getColorClassName} from "constants/colors";
import {AdminPageHeader} from "../../components/AdminPageHeader";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {ADMINISTRATORS_PATH, AdministratorsLocationState, isUserId, normalizeUserId, useAccountTypeLabel} from "./adminUsers";

type Lookup = {state: "idle"} | {state: "loading"} | {state: "found"; user: AdminUserPreviewDto} | {state: "failed"; message: string};

const ID = "admin-add-administrator";
const FIELD_ID = `${ID}-user-id`;
const HINT_ID = `${FIELD_ID}-hint`;
const FIELD_ERROR_ID = `${FIELD_ID}-error`;
const CONFIRM_HINT_ID = `${ID}-confirm-hint`;

/**
 * Page to make a person an administrator: look up the user id the person copied from the profile, check the preview,
 * confirm that it is the person's account and add. Returns to the list afterwards, which focuses the new row.
 */
export const AddAdministrator = () => {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const announce = useAdminAnnounce();
  const accountTypeLabel = useAccountTypeLabel();

  const [userId, setUserId] = useState("");
  const [fieldError, setFieldError] = useState<string>();
  const [lookup, setLookup] = useState<Lookup>({state: "idle"});
  const [confirmed, setConfirmed] = useState(false);
  const [showConfirmHint, setShowConfirmHint] = useState(false);
  const [adding, setAdding] = useState(false);
  const [addError, setAddError] = useState<string>();
  // answers of a lookup are ignored once the user id was changed or looked up again
  const lookupRequest = useRef(0);
  // guards against a second request before the state is updated, e.g. on a double click
  const addingRef = useRef(false);
  const fieldRef = useRef<HTMLInputElement>(null);
  // the field is focused after a submit that it rejected, so the error is read and can be fixed right away
  const [focusField, setFocusField] = useState(false);

  useEffect(() => {
    if (!focusField) return;
    fieldRef.current?.focus();
    setFocusField(false);
  }, [focusField]);

  // a preview and its confirmation belong to exactly one user id
  const resetPreview = () => {
    lookupRequest.current += 1;
    setLookup({state: "idle"});
    setConfirmed(false);
    setShowConfirmHint(false);
    setAddError(undefined);
  };

  const changeUserId = (event: ChangeEvent<HTMLInputElement>) => {
    setUserId(event.target.value);
    setFieldError(undefined);
    resetPreview();
  };

  const lookUp = (event: FormEvent) => {
    event.preventDefault();
    resetPreview();

    const id = normalizeUserId(userId);
    if (!id) {
      setFieldError(t("Admin.Administrators.userIdRequired"));
      setFocusField(true);
      return;
    }
    if (!isUserId(id)) {
      setFieldError(t("Admin.Administrators.invalidId"));
      setFocusField(true);
      return;
    }
    setFieldError(undefined);

    const request = lookupRequest.current;
    setLookup({state: "loading"});
    API.getAdminUserPreview(id)
      .then((user) => {
        if (request !== lookupRequest.current) return;
        setLookup({state: "found", user});
      })
      .catch((error: unknown) => {
        if (request !== lookupRequest.current) return;
        const apiError = error instanceof ApiError ? error : undefined;
        if (apiError?.status === 400) {
          setLookup({state: "idle"});
          setFieldError(t("Admin.Administrators.invalidId"));
          setFocusField(true);
        } else if (apiError?.code === "USER_NOT_FOUND") {
          setLookup({state: "failed", message: t("Admin.Administrators.notFound")});
        } else {
          setLookup({state: "failed", message: t("Admin.Administrators.lookUpFailed")});
        }
      });
  };

  const add = (user: AdminUserPreviewDto) => {
    if (!confirmed) {
      setShowConfirmHint(true);
      return;
    }
    if (addingRef.current) return;
    addingRef.current = true;
    setAdding(true);
    setAddError(undefined);
    // a failure is only shown while the preview it belongs to is still shown
    const preview = lookupRequest.current;

    API.addInstanceAdmin(user.id)
      .then((admin) => {
        announce(t("Admin.Administrators.added", {name: admin.name}));
        const state: AdministratorsLocationState = {focusAdminId: admin.id};
        navigate(ADMINISTRATORS_PATH, {state});
      })
      .catch((error: unknown) => {
        if (preview !== lookupRequest.current) return;
        const code = error instanceof ApiError ? error.code : undefined;
        if (code === "ANONYMOUS_USER") {
          setAddError(t("Admin.Administrators.anonymous"));
        } else if (code === "USER_NOT_FOUND") {
          setAddError(t("Admin.Administrators.notFound"));
        } else {
          setAddError(t("Admin.Administrators.addFailed", {name: user.name}));
        }
      })
      .finally(() => {
        addingRef.current = false;
        setAdding(false);
      });
  };

  const renderPreview = (user: AdminUserPreviewDto) => {
    const anonymous = user.accountType === ACCOUNT_TYPE_ANONYMOUS;
    const alreadyAdmin = user.instanceRole === "ADMIN";
    const canAdd = !anonymous && !alreadyAdmin;

    return (
      <>
        <AdminCard title={t("Admin.Administrators.preview")}>
          <div className="admin-add-administrator__preview">
            <div className="admin-add-administrator__person">
              <span className="admin-administrators__name">{user.name}</span>
              <span className="admin-administrators__account-type">{accountTypeLabel(user.accountType)}</span>
              <span className="admin-administrators__account-type">{t("Admin.Administrators.boards", {count: user.boardCount})}</span>
              <code className="admin-add-administrator__id">{user.id}</code>
            </div>
            {alreadyAdmin && <AdminStatusBadge>{t("Admin.Administrators.alreadyAdmin")}</AdminStatusBadge>}
          </div>
          {anonymous && (
            <p className="admin-administrators__error admin-add-administrator__message" role="alert">
              {t("Admin.Administrators.anonymous")}
            </p>
          )}
        </AdminCard>
        {canAdd && (
          <div className="admin-add-administrator__confirm">
            <label className="admin-add-administrator__checkbox">
              <input
                type="checkbox"
                checked={confirmed}
                onChange={(event) => {
                  setConfirmed(event.target.checked);
                  setShowConfirmHint(false);
                }}
              />
              {t("Admin.Administrators.confirmCheck")}
            </label>
            {showConfirmHint && (
              <p id={CONFIRM_HINT_ID} className="admin-administrators__error">
                {t("Admin.Administrators.confirmFirst")}
              </p>
            )}
          </div>
        )}
      </>
    );
  };

  const user = lookup.state === "found" ? lookup.user : undefined;
  const canAdd = !!user && user.accountType !== ACCOUNT_TYPE_ANONYMOUS && user.instanceRole !== "ADMIN";
  const describedBy = [fieldError && FIELD_ERROR_ID, HINT_ID].filter(Boolean).join(" ");

  return (
    <section className="admin-section admin-add-administrator" aria-labelledby={`${ID}-title`}>
      <AdminPageHeader title={t("Admin.Administrators.addTitle")} description={t("Admin.Administrators.addDescription")} titleId={`${ID}-title`} />
      <div className="admin-section__content">
        <form className="admin-add-administrator__lookup" onSubmit={lookUp} noValidate>
          <label htmlFor={FIELD_ID} className="admin-add-administrator__label">
            {t("Admin.Administrators.userId")}
          </label>
          <div className="admin-add-administrator__field-row">
            <input
              id={FIELD_ID}
              ref={fieldRef}
              className="admin-add-administrator__input"
              type="text"
              autoComplete="off"
              spellCheck={false}
              value={userId}
              onChange={changeUserId}
              aria-invalid={fieldError ? true : undefined}
              aria-describedby={describedBy}
            />
            <button
              type="submit"
              className={classNames("button", "button--secondary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))}
              aria-busy={lookup.state === "loading" || undefined}
            >
              {t("Admin.Administrators.lookUp")}
            </button>
          </div>
          {fieldError && (
            <p id={FIELD_ERROR_ID} className="admin-administrators__error">
              {fieldError}
            </p>
          )}
          <p id={HINT_ID} className="admin-section__hint">
            {t("Admin.Administrators.userIdHint")}
          </p>
        </form>

        {lookup.state === "loading" && (
          <p className="admin-section__hint" role="status">
            {t("Admin.Administrators.lookingUp")}
          </p>
        )}
        {lookup.state === "failed" && (
          <p className="admin-administrators__error" role="alert">
            {lookup.message}
          </p>
        )}
        {user && renderPreview(user)}

        {addError && (
          <p className="admin-administrators__error" role="alert">
            {addError}
          </p>
        )}

        <div className="admin-add-administrator__footer">
          <Link to={ADMINISTRATORS_PATH} className={classNames("button", "button--secondary", getColorClassName(ADMIN_ACCENT_COLOR))}>
            {t("Admin.Administrators.cancel")}
          </Link>
          {user && canAdd && (
            <button
              type="button"
              className={classNames("button", "button--primary", getColorClassName(ADMIN_ACCENT_COLOR), {"admin-add-administrator__submit--unavailable": !confirmed})}
              aria-disabled={!confirmed || adding ? true : undefined}
              aria-busy={adding || undefined}
              aria-describedby={showConfirmHint ? CONFIRM_HINT_ID : undefined}
              onClick={() => add(user)}
            >
              {adding ? t("Admin.Administrators.adding") : t("Admin.Administrators.makeAdmin", {name: user.name})}
            </button>
          )}
        </div>
      </div>
    </section>
  );
};
