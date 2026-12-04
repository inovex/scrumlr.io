import {Fragment, ReactNode, useEffect} from "react";
import classNames from "classnames";
import {useTranslation} from "react-i18next";
import {useAppDispatch, useAppSelector} from "store";
import {AccessPolicy} from "store/features/board/types";
import {fetchInstanceSettings, InstanceSettingKey, updateInstanceSetting} from "store/features/instanceSettings";
import {KeyProtectedIcon, LockClosedIcon, OpenIcon} from "components/Icon";
import {ValidationError} from "components/ValidationError";
import {TranslationKey} from "utils/i18n";
import {AdminSection} from "../../components/AdminSection";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {AdminSwitch} from "../../components/AdminSwitch";
import "./BoardDefaults.scss";

// all access policies in the order they are offered everywhere
const ACCESS_POLICIES: {policy: AccessPolicy; labelKey: TranslationKey; icon: ReactNode}[] = [
  {policy: "PUBLIC", labelKey: "BoardSettings.AccessPolicyPublicLabel", icon: <OpenIcon />},
  {policy: "BY_INVITE", labelKey: "BoardSettings.AccessPolicyByInviteLabel", icon: <LockClosedIcon />},
  {policy: "BY_PASSPHRASE", labelKey: "BoardSettings.AccessPolicyByPassphraseLabel", icon: <KeyProtectedIcon />},
];

// defaults applied to new boards; the labels are the ones of the board settings
const BOARD_FLAGS: {key: InstanceSettingKey; labelKey: TranslationKey}[] = [
  {key: "boardDefaultShowAuthors", labelKey: "BoardSettings.ShowAuthorOption"},
  {key: "boardDefaultShowNotesOfOtherUsers", labelKey: "BoardSettings.ShowOtherUsersNotesOption"},
  {key: "boardDefaultShowNoteReactions", labelKey: "BoardSettings.ShowNoteReactionsOptions"},
  {key: "boardDefaultAllowStacking", labelKey: "BoardSettings.AllowNoteRepositioningOption"},
];

const SAVE_ERROR_KEYS: Partial<Record<string, TranslationKey>> = {
  DEFAULT_POLICY_NOT_ALLOWED: "Admin.Error.defaultPolicyNotAllowed",
  NO_ALLOWED_POLICY: "Admin.Error.noAllowedPolicy",
};

const DEFAULT_ACCESS_TITLE_ID = "admin-board-defaults-default-access";
const ALLOWED_ACCESS_TITLE_ID = "admin-board-defaults-allowed-access";
const ALLOWED_ACCESS_HINT_ID = "admin-board-defaults-allowed-hint";
const DEFAULT_MUST_STAY_ALLOWED_ID = "admin-board-defaults-default-must-stay-allowed";

const isAccessPolicy = (value: unknown): value is AccessPolicy => ACCESS_POLICIES.some(({policy}) => policy === value);

/**
 * Board defaults of the instance: default and allowed access policies and the settings of new boards.
 * Changes are saved immediately and only shown once the server confirmed them.
 */
export const BoardDefaults = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const {status, settings, pending, errors} = useAppSelector((state) => state.instanceSettings);

  useEffect(() => {
    if (status === "idle") {
      dispatch(fetchInstanceSettings());
    }
  }, [dispatch, status]);

  const errorText = (key: InstanceSettingKey) => {
    const code = errors[key];
    return code ? t(SAVE_ERROR_KEYS[code] ?? "Admin.Error.save") : undefined;
  };

  const renderContent = () => {
    if (status === "error") {
      return <AdminLoadError onRetry={() => dispatch(fetchInstanceSettings())} />;
    }
    if (status !== "loaded") {
      return <AdminLoading />;
    }

    const defaultPolicy = isAccessPolicy(settings.boardDefaultAccessPolicy) ? settings.boardDefaultAccessPolicy : undefined;
    const allowedPolicies = (Array.isArray(settings.allowedAccessPolicies) ? settings.allowedAccessPolicies : []).filter(isAccessPolicy);
    const defaultPending = !!pending.boardDefaultAccessPolicy;
    const allowedPending = !!pending.allowedAccessPolicies;
    const defaultError = errorText("boardDefaultAccessPolicy");
    const allowedError = errorText("allowedAccessPolicies");

    // only allowed policies can be the default
    const defaultOptions = ACCESS_POLICIES.filter(({policy}) => allowedPolicies.includes(policy) || policy === defaultPolicy);

    const chooseDefault = (policy: AccessPolicy) => {
      if (defaultPending || policy === defaultPolicy) return;
      dispatch(updateInstanceSetting({key: "boardDefaultAccessPolicy", value: policy}));
    };

    const setAllowed = (policy: AccessPolicy, allowed: boolean) => {
      const next = allowed ? [...allowedPolicies, policy] : allowedPolicies.filter((candidate) => candidate !== policy);
      dispatch(updateInstanceSetting({key: "allowedAccessPolicies", value: next}));
    };

    return (
      <>
        <div>
          <h3 id={DEFAULT_ACCESS_TITLE_ID} className="admin-section__group-title">
            {t("Admin.BoardDefaults.defaultAccess")}
          </h3>
          <div role="radiogroup" aria-labelledby={DEFAULT_ACCESS_TITLE_ID} aria-busy={defaultPending || undefined} className="settings-dialog__group">
            {defaultOptions.map(({policy, labelKey, icon}, index) => (
              <Fragment key={policy}>
                {index > 0 && <hr className="settings-dialog__separator" />}
                <button
                  type="button"
                  role="radio"
                  aria-checked={policy === defaultPolicy}
                  aria-disabled={defaultPending || undefined}
                  className={classNames("board-defaults__access-option", {"board-defaults__access-option--selected": policy === defaultPolicy})}
                  onClick={() => chooseDefault(policy)}
                >
                  <span className="board-defaults__access-option-icon" aria-hidden>
                    {icon}
                  </span>
                  <span className="board-defaults__access-option-label">{t(labelKey)}</span>
                  <span className="board-defaults__access-option-indicator" aria-hidden />
                </button>
              </Fragment>
            ))}
          </div>
          {defaultError && (
            <span className="admin-section__error">
              <ValidationError>{defaultError}</ValidationError>
            </span>
          )}
        </div>

        <div role="group" aria-labelledby={ALLOWED_ACCESS_TITLE_ID} aria-describedby={ALLOWED_ACCESS_HINT_ID}>
          <h3 id={ALLOWED_ACCESS_TITLE_ID} className="admin-section__group-title">
            {t("Admin.BoardDefaults.allowedAccess")}
          </h3>
          <p id={ALLOWED_ACCESS_HINT_ID} className="admin-section__hint">
            {t("Admin.BoardDefaults.allowedHint")}
          </p>
          <div className="settings-dialog__group">
            {ACCESS_POLICIES.map(({policy, labelKey}, index) => {
              const allowed = allowedPolicies.includes(policy);
              const isDefault = policy === defaultPolicy;
              // the default policy and the last allowed policy must stay allowed
              const mustStayAllowed = isDefault || (allowed && allowedPolicies.length === 1);
              return (
                <div key={policy}>
                  {index > 0 && <hr className="settings-dialog__separator" />}
                  <AdminSwitch
                    id={`admin-board-defaults-allowed-${policy}`}
                    label={t(labelKey)}
                    hint={isDefault ? t("Admin.BoardDefaults.isDefault") : undefined}
                    checked={allowed}
                    pending={allowedPending}
                    inactive={mustStayAllowed}
                    describedById={isDefault ? DEFAULT_MUST_STAY_ALLOWED_ID : undefined}
                    onToggle={(value) => setAllowed(policy, value)}
                  />
                </div>
              );
            })}
          </div>
          <p id={DEFAULT_MUST_STAY_ALLOWED_ID} className="admin-section__option-hint">
            {t("Admin.BoardDefaults.defaultMustStayAllowed")}
          </p>
          {allowedError && (
            <span className="admin-section__error">
              <ValidationError>{allowedError}</ValidationError>
            </span>
          )}
        </div>

        <div role="group" aria-labelledby="admin-board-defaults-new-boards">
          <h3 id="admin-board-defaults-new-boards" className="admin-section__group-title">
            {t("Admin.BoardDefaults.newBoards")}
          </h3>
          <div className="settings-dialog__group">
            {BOARD_FLAGS.map(({key, labelKey}, index) => (
              <div key={key}>
                {index > 0 && <hr className="settings-dialog__separator" />}
                <AdminSwitch
                  id={`admin-board-defaults-${key}`}
                  label={t(labelKey)}
                  checked={settings[key] === true}
                  pending={!!pending[key]}
                  error={errorText(key)}
                  onToggle={(value) => dispatch(updateInstanceSetting({key, value}))}
                />
              </div>
            ))}
          </div>
        </div>
      </>
    );
  };

  return <AdminSection section="BoardDefaults">{renderContent()}</AdminSection>;
};
