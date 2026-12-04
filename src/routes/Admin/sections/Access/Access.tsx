import {useEffect} from "react";
import {useTranslation} from "react-i18next";
import {useAppDispatch, useAppSelector} from "store";
import {fetchInstanceSettings, InstanceSettingKey, updateInstanceSetting} from "store/features/instanceSettings";
import {InfoIcon} from "components/Icon";
import {TranslationKey} from "utils/i18n";
import {AdminSection} from "../../components/AdminSection";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {AdminSwitch} from "../../components/AdminSwitch";

type AccessSwitchConfig = {key: InstanceSettingKey; labelKey: TranslationKey; hintKey?: TranslationKey};

const ANONYMOUS_LOGIN: AccessSwitchConfig = {key: "anonymousLoginEnabled", labelKey: "Admin.Access.allowAnonymousLogin", hintKey: "Admin.Access.allowAnonymousLoginHint"};

// these permissions only have an effect while anonymous sign-in is allowed
const ANONYMOUS_PERMISSIONS: AccessSwitchConfig[] = [
  {key: "anonymousBoardCreationEnabled", labelKey: "Admin.Access.createBoards"},
  {key: "anonymousJoinEnabled", labelKey: "Admin.Access.joinBoards", hintKey: "Admin.Access.joinBoardsHint"},
  {key: "anonymousCustomTemplatesEnabled", labelKey: "Admin.Access.customTemplates"},
  {key: "anonymousHistoryEnabled", labelKey: "Admin.Access.history"},
];

const SAVE_ERROR_KEYS: Partial<Record<string, TranslationKey>> = {
  NO_LOGIN_METHOD: "Admin.Error.noLoginMethod",
};

const DEPENDENCY_HINT_ID = "admin-access-depends-on-anonymous";

export const Access = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const {status, settings, pending, errors} = useAppSelector((state) => state.instanceSettings);

  useEffect(() => {
    if (status === "idle") {
      dispatch(fetchInstanceSettings());
    }
  }, [dispatch, status]);

  const renderSwitch = ({key, labelKey, hintKey}: AccessSwitchConfig, withoutEffect = false) => {
    const errorCode = errors[key];
    return (
      <AdminSwitch
        key={key}
        id={`admin-access-${key}`}
        label={t(labelKey)}
        hint={hintKey ? t(hintKey) : undefined}
        checked={settings[key] === true}
        pending={!!pending[key]}
        inactive={withoutEffect}
        describedById={withoutEffect ? DEPENDENCY_HINT_ID : undefined}
        error={errorCode ? t(SAVE_ERROR_KEYS[errorCode] ?? "Admin.Error.save") : undefined}
        onToggle={(value) => dispatch(updateInstanceSetting({key, value}))}
      />
    );
  };

  const renderContent = () => {
    if (status === "error") {
      return <AdminLoadError onRetry={() => dispatch(fetchInstanceSettings())} />;
    }
    if (status !== "loaded") {
      return <AdminLoading />;
    }

    const anonymousLoginAllowed = settings.anonymousLoginEnabled === true;
    return (
      <>
        <div className="settings-dialog__group">{renderSwitch(ANONYMOUS_LOGIN)}</div>
        <div role="group" aria-labelledby="admin-access-anonymous-may">
          <h3 id="admin-access-anonymous-may" className="admin-section__group-title">
            {t("Admin.Access.anonymousMay")}
          </h3>
          {!anonymousLoginAllowed && (
            <p id={DEPENDENCY_HINT_ID} className="admin-section__info">
              <InfoIcon aria-hidden />
              {t("Admin.Access.dependsOnAnonymous")}
            </p>
          )}
          <div className="settings-dialog__group">
            {ANONYMOUS_PERMISSIONS.map((permission, index) => (
              <div key={permission.key}>
                {index > 0 && <hr className="settings-dialog__separator" />}
                {renderSwitch(permission, !anonymousLoginAllowed)}
              </div>
            ))}
          </div>
        </div>
      </>
    );
  };

  return <AdminSection section="Access">{renderContent()}</AdminSection>;
};
