import {FormEvent, MouseEvent, ReactNode, useEffect, useState} from "react";
import classNames from "classnames";
import {useTranslation} from "react-i18next";
import {useAppDispatch} from "store";
import {AccessPolicy} from "store/features/board/types";
import {saveInstanceSettings} from "store/features/instanceSettings";
import {CheckDoneIcon, KeyProtectedIcon, LockClosedIcon, OpenIcon, WarningIcon} from "components/Icon";
import {getColorClassName} from "constants/colors";
import {TranslationKey} from "utils/i18n";
import {AdminCard} from "../../components/AdminCard";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {useUnsavedChangesGuard} from "../../components/UnsavedChanges/useUnsavedChangesGuard";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import "components/Button/Button.scss";

// all access policies in the order they are offered everywhere
export const ACCESS_POLICIES: {policy: AccessPolicy; labelKey: TranslationKey; icon: ReactNode}[] = [
  {policy: "PUBLIC", labelKey: "BoardSettings.AccessPolicyPublicLabel", icon: <OpenIcon />},
  {policy: "BY_INVITE", labelKey: "BoardSettings.AccessPolicyByInviteLabel", icon: <LockClosedIcon />},
  {policy: "BY_PASSPHRASE", labelKey: "BoardSettings.AccessPolicyByPassphraseLabel", icon: <KeyProtectedIcon />},
];

const SAVE_ERROR_KEYS: Partial<Record<string, TranslationKey>> = {
  DEFAULT_POLICY_NOT_ALLOWED: "Admin.Error.defaultPolicyNotAllowed",
  NO_ALLOWED_POLICY: "Admin.Error.noAllowedPolicy",
};

// how long "Saved" stays visible after a successful save
const SAVED_VISIBLE_MS = 2000;

const TITLE_ID = "admin-board-defaults-access-policies";
const DESCRIPTION_ID = "admin-board-defaults-access-policies-description";

export type AccessPolicies = {defaultPolicy?: AccessPolicy; allowed: AccessPolicy[]};

const samePolicies = (a: AccessPolicies, b: AccessPolicies) =>
  a.defaultPolicy === b.defaultPolicy && a.allowed.length === b.allowed.length && a.allowed.every((policy) => b.allowed.includes(policy));

// the order of the allowed policies follows the order in which they are offered
const inOfferedOrder = (policies: AccessPolicy[]) => ACCESS_POLICIES.map(({policy}) => policy).filter((policy) => policies.includes(policy));

// clicks on a control that can't be used at the moment must not change its native checked state
const preventWhen = (unavailable: boolean) => (event: MouseEvent<HTMLInputElement>) => {
  if (unavailable) event.preventDefault();
};

type AccessPoliciesFormProps = {
  // values confirmed by the server
  saved: AccessPolicies;
};

/**
 * Allowed and default access policies of new boards as one table, saved explicitly together in one request.
 * Default and allowed policies depend on each other (the default must be allowed), so changes are collected first
 * and never saved in an inconsistent intermediate state. Leaving the page with unsaved changes asks for confirmation.
 */
export const AccessPoliciesForm = ({saved}: AccessPoliciesFormProps) => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const announce = useAdminAnnounce();

  // changes not saved yet; null while the confirmed values are shown
  const [draft, setDraft] = useState<AccessPolicies | null>(null);
  const [saving, setSaving] = useState(false);
  const [errorCode, setErrorCode] = useState<string | null>(null);
  const [showSaved, setShowSaved] = useState(false);

  const current = draft ?? saved;
  const dirty = !!draft && !samePolicies(draft, saved);
  const leaveDialog = useUnsavedChangesGuard(dirty);

  useEffect(() => {
    if (!showSaved) return undefined;
    const timeout = setTimeout(() => setShowSaved(false), SAVED_VISIBLE_MS);
    return () => clearTimeout(timeout);
  }, [showSaved]);

  const change = (next: AccessPolicies) => {
    // the values being saved are kept until the server answered
    if (saving) return;
    setDraft(next);
    setShowSaved(false);
    setErrorCode(null);
  };

  const setAllowed = (policy: AccessPolicy, allowed: boolean) =>
    change({...current, allowed: allowed ? inOfferedOrder([...current.allowed, policy]) : current.allowed.filter((candidate) => candidate !== policy)});

  const discard = () => {
    setDraft(null);
    setErrorCode(null);
  };

  const save = (event: FormEvent) => {
    event.preventDefault();
    if (!dirty || saving) return;
    setSaving(true);
    setErrorCode(null);
    dispatch(saveInstanceSettings({boardDefaultAccessPolicy: current.defaultPolicy, allowedAccessPolicies: inOfferedOrder(current.allowed)}))
      .unwrap()
      .then(() => {
        setDraft(null);
        setShowSaved(true);
        announce(t("Admin.BoardDefaults.policiesSaved"));
      })
      .catch((code: string) => {
        setErrorCode(code);
        announce(t("Admin.BoardDefaults.policiesNotSaved", {error: t(SAVE_ERROR_KEYS[code] ?? "Admin.Error.save"), interpolation: {escapeValue: false}}));
      })
      .finally(() => setSaving(false));
  };

  const saveUnavailable = !dirty || saving;

  return (
    <form className="board-defaults__policies" aria-labelledby={TITLE_ID} aria-describedby={DESCRIPTION_ID} onSubmit={save} noValidate>
      <AdminCard title={<span id={TITLE_ID}>{t("Admin.BoardDefaults.accessPolicies")}</span>} description={<span id={DESCRIPTION_ID}>{t("Admin.BoardDefaults.allowedHint")}</span>}>
        <table className="board-defaults__table" aria-labelledby={TITLE_ID}>
          <thead>
            <tr>
              <th scope="col">{t("Admin.BoardDefaults.policyColumn")}</th>
              <th scope="col" className="board-defaults__control-column">
                {t("Admin.BoardDefaults.allowedColumn")}
              </th>
              <th scope="col" className="board-defaults__control-column">
                {t("Admin.BoardDefaults.defaultColumn")}
              </th>
            </tr>
          </thead>
          <tbody>
            {ACCESS_POLICIES.map(({policy, labelKey, icon}) => {
              const label = t(labelKey);
              const allowed = current.allowed.includes(policy);
              const isDefault = policy === current.defaultPolicy;
              // the default must stay allowed; another default has to be chosen first
              const allowedLocked = isDefault && allowed;
              // only allowed policies can become the default
              const defaultLocked = !allowed && !isDefault;
              const reasonId = `admin-board-defaults-${policy}-reason`;
              let reason: string | undefined;
              if (allowedLocked) reason = t("Admin.BoardDefaults.defaultMustStayAllowed");
              else if (defaultLocked) reason = t("Admin.BoardDefaults.onlyAllowedAsDefault");

              return (
                <tr key={policy} className={classNames({"board-defaults__row--not-allowed": !allowed})}>
                  <th scope="row">
                    <div className="board-defaults__policy">
                      <span className="board-defaults__policy-icon" aria-hidden>
                        {icon}
                      </span>
                      <div className="board-defaults__policy-text">
                        <span className="board-defaults__policy-label">{label}</span>
                        {reason && (
                          <span id={reasonId} className="board-defaults__reason">
                            <LockClosedIcon className="board-defaults__reason-icon" aria-hidden />
                            {reason}
                          </span>
                        )}
                      </div>
                    </div>
                  </th>
                  <td className="board-defaults__control-column">
                    <input
                      type="checkbox"
                      className="board-defaults__checkbox"
                      aria-label={t("Admin.BoardDefaults.allowPolicy", {policy: label})}
                      checked={allowed}
                      aria-disabled={allowedLocked || undefined}
                      aria-describedby={allowedLocked ? reasonId : undefined}
                      onClick={preventWhen(allowedLocked)}
                      onChange={(event) => {
                        if (!allowedLocked) setAllowed(policy, event.target.checked);
                      }}
                    />
                  </td>
                  <td className="board-defaults__control-column">
                    <input
                      type="radio"
                      name="board-default-access-policy"
                      className="board-defaults__radio"
                      aria-label={t("Admin.BoardDefaults.makeDefault", {policy: label})}
                      checked={isDefault}
                      aria-disabled={defaultLocked || undefined}
                      aria-describedby={defaultLocked ? reasonId : undefined}
                      onClick={preventWhen(defaultLocked)}
                      onChange={() => {
                        if (!defaultLocked) change({...current, defaultPolicy: policy});
                      }}
                    />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
        <div className="board-defaults__footer">
          <div className="board-defaults__footer-status">
            {saving && (
              <span className="board-defaults__saving">
                <span className="board-defaults__spinner" aria-hidden />
                {t("Admin.Status.saving")}
              </span>
            )}
            {errorCode && !saving && (
              <p className="board-defaults__error">
                <WarningIcon className="board-defaults__status-icon" aria-hidden />
                {t(SAVE_ERROR_KEYS[errorCode] ?? "Admin.Error.save")}
              </p>
            )}
            {showSaved && !dirty && (
              <span className="board-defaults__saved">
                <CheckDoneIcon className="board-defaults__status-icon" aria-hidden />
                {t("Admin.Status.saved")}
              </span>
            )}
          </div>
          {/* only offered while there is something to discard */}
          {dirty && (
            <button
              type="button"
              className={classNames("button", "button--secondary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))}
              aria-disabled={saving || undefined}
              onClick={() => {
                if (!saving) discard();
              }}
            >
              {t("Admin.BoardDefaults.discard")}
            </button>
          )}
          <button
            type="submit"
            className={classNames("button", "button--primary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))}
            aria-disabled={saveUnavailable || undefined}
            aria-busy={saving || undefined}
          >
            {t("Admin.BoardDefaults.save")}
          </button>
        </div>
      </AdminCard>
      {leaveDialog}
    </form>
  );
};
