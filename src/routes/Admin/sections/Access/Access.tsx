import {useEffect, useState} from "react";
import {useTranslation} from "react-i18next";
import {useAppDispatch, useAppSelector} from "store";
import {fetchInstanceSettings, InstanceSettingKey, updateInstanceSetting} from "store/features/instanceSettings";
import {LockClosedIcon} from "components/Icon";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {TranslationKey} from "utils/i18n";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {AdminSettingRow} from "../../components/AdminSettingRow";
import "./Access.scss";

type AccessSwitchConfig = {key: InstanceSettingKey; labelKey: TranslationKey; descriptionKey?: TranslationKey};

const ANONYMOUS_LOGIN: AccessSwitchConfig = {key: "anonymousLoginEnabled", labelKey: "Admin.Access.allowAnonymousLogin", descriptionKey: "Admin.Access.allowAnonymousLoginHint"};

// these permissions only have an effect while anonymous sign-in is allowed
const ANONYMOUS_PERMISSIONS: AccessSwitchConfig[] = [
  {key: "anonymousBoardCreationEnabled", labelKey: "Admin.Access.createBoards"},
  {key: "anonymousJoinEnabled", labelKey: "Admin.Access.joinBoards", descriptionKey: "Admin.Access.joinBoardsHint"},
  {key: "anonymousCustomTemplatesEnabled", labelKey: "Admin.Access.customTemplates"},
  {key: "anonymousHistoryEnabled", labelKey: "Admin.Access.history"},
];

const SAVE_ERROR_KEYS: Partial<Record<string, TranslationKey>> = {
  NO_LOGIN_METHOD: "Admin.Error.noLoginMethod",
};

const switchId = (key: InstanceSettingKey) => `admin-access-${key}`;
const DEPENDENCY_HINT_ID = "admin-access-depends-on-anonymous";

/**
 * Anonymous access: the main switch for anonymous sign-in and, as indented sub group, the permissions of anonymous users.
 * The permissions are locked (but keep their values) while anonymous sign-in is off.
 * Turning anonymous sign-in off asks for confirmation while anonymous users may join boards.
 */
export const Access = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const {status, settings, pending, errors} = useAppSelector((state) => state.instanceSettings);
  const [confirmTurnOff, setConfirmTurnOff] = useState(false);

  useEffect(() => {
    if (status === "idle") {
      dispatch(fetchInstanceSettings());
    }
  }, [dispatch, status]);

  const update = (key: InstanceSettingKey, value: boolean) => dispatch(updateInstanceSetting({key, value}));

  const toggleAnonymousLogin = (value: boolean) => {
    // turning it off affects everyone who wants to join anonymously, so it is confirmed first
    if (!value && settings.anonymousJoinEnabled === true) {
      setConfirmTurnOff(true);
      return;
    }
    update("anonymousLoginEnabled", value);
  };

  const closeConfirmation = (turnOff: boolean) => {
    setConfirmTurnOff(false);
    if (turnOff) {
      update("anonymousLoginEnabled", false);
    }
    document.getElementById(switchId("anonymousLoginEnabled"))?.focus();
  };

  const renderRow = ({key, labelKey, descriptionKey}: AccessSwitchConfig, onToggle: (value: boolean) => void, lockedReason?: string) => {
    const errorCode = errors[key];
    return (
      <AdminSettingRow
        key={key}
        id={switchId(key)}
        label={t(labelKey)}
        description={descriptionKey ? t(descriptionKey) : undefined}
        checked={settings[key] === true}
        pending={!!pending[key]}
        error={errorCode ? t(SAVE_ERROR_KEYS[errorCode] ?? "Admin.Error.save") : undefined}
        lockedReason={lockedReason}
        lockedReasonId={lockedReason ? DEPENDENCY_HINT_ID : undefined}
        onToggle={onToggle}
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
    const lockedReason = anonymousLoginAllowed ? undefined : t("Admin.Access.dependsOnAnonymous");

    return (
      <AdminCard>
        {renderRow(ANONYMOUS_LOGIN, toggleAnonymousLogin)}
        <fieldset className="admin-access__permissions">
          <legend className="admin-access__legend">{t("Admin.Access.anonymousMay")}</legend>
          {lockedReason && (
            <p id={DEPENDENCY_HINT_ID} className="admin-access__locked-hint">
              <LockClosedIcon aria-hidden />
              {lockedReason}
            </p>
          )}
          <div className="admin-access__rows">{ANONYMOUS_PERMISSIONS.map((permission) => renderRow(permission, (value) => update(permission.key, value), lockedReason))}</div>
        </fieldset>
      </AdminCard>
    );
  };

  return (
    <AdminSection section="Access">
      {renderContent()}
      {confirmTurnOff && (
        <ConfirmationDialog
          title={t("Admin.Access.turnOffTitle")}
          text={t("Admin.Access.turnOffText")}
          onAccept={() => closeConfirmation(true)}
          onAcceptLabel={t("Admin.Access.turnOffAccept")}
          variant="danger"
          onDecline={() => closeConfirmation(false)}
          onDeclineLabel={t("ConfirmationDialog.cancel")}
        />
      )}
    </AdminSection>
  );
};
