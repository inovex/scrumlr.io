import {Select} from "components/Select/Select";
import {SelectOption} from "components/Select/SelectOption/SelectOption";
import {OpenIcon as GlobeIcon, LockClosedIcon, KeyProtectedIcon} from "components/Icon";
import {ReactNode, useState} from "react";
import {useTranslation} from "react-i18next";
import {isEqual} from "underscore";
import {useAppSelector} from "store";
import {AccessPolicy, CreateSessionAccessPolicy} from "store/features";
import {Input} from "components/Input/Input";
import {SimpleModal} from "components/Templates";
import {TranslationKey} from "utils/i18n";
import "./AccessSettings.scss";

type AccessSettingsProps = {
  onCancel: () => void;
  onSelectSessionPolicy: (accessPolicyData: CreateSessionAccessPolicy) => void;
  cancelLabel: string;
  confirmLabel: string;
};

type AccessPolicyOption = {policy: AccessPolicy; labelKey: TranslationKey; descriptionKey: TranslationKey; icon: ReactNode};

// all options in the order they are offered; only the ones allowed on this instance are shown
const ACCESS_POLICY_OPTIONS: AccessPolicyOption[] = [
  {policy: "PUBLIC", labelKey: "Templates.AccessSettings.Options.Public.title", descriptionKey: "Templates.AccessSettings.Options.Public.description", icon: <GlobeIcon />},
  {
    policy: "BY_INVITE",
    labelKey: "Templates.AccessSettings.Options.By_Invite.title",
    descriptionKey: "Templates.AccessSettings.Options.By_Invite.description",
    icon: <LockClosedIcon />,
  },
  {
    policy: "BY_PASSPHRASE",
    labelKey: "Templates.AccessSettings.Options.By_Passphrase.title",
    descriptionKey: "Templates.AccessSettings.Options.By_Passphrase.description",
    icon: <KeyProtectedIcon />,
  },
];

export const AccessSettings = (props: AccessSettingsProps) => {
  const {t} = useTranslation();

  const allowedAccessPolicies = useAppSelector((state) => state.view.allowedAccessPolicies, isEqual);
  const defaultAccessPolicy = useAppSelector((state) => state.view.boardDefaults.accessPolicy);

  // the select works with the index of the visible options, so the index is always translated via this list
  const options = ACCESS_POLICY_OPTIONS.filter((option) => allowedAccessPolicies.includes(option.policy));

  // preselect the default policy of the instance (or the first allowed one, should the default not be allowed)
  const [activeAccessSettingIndex, setActiveAccessSettingIndex] = useState(() =>
    Math.max(
      0,
      options.findIndex((option) => option.policy === defaultAccessPolicy)
    )
  );
  const [passwordInput, setPasswordInput] = useState("");

  const selectedPolicy: AccessPolicy = options[activeAccessSettingIndex]?.policy ?? options[0]?.policy ?? "PUBLIC";

  const disableIfEmptyPassword = selectedPolicy === "BY_PASSPHRASE" && !passwordInput;

  const getSessionAccessPolicy = (): CreateSessionAccessPolicy => {
    if (selectedPolicy === "BY_PASSPHRASE") {
      return {policy: selectedPolicy, passphrase: passwordInput};
    }
    return {policy: selectedPolicy};
  };

  const onStartSession = () => {
    if (disableIfEmptyPassword) return;
    props.onSelectSessionPolicy(getSessionAccessPolicy());
  };

  return (
    <SimpleModal
      className="access-settings"
      title={t("Templates.AccessSettings.title")}
      secondaryButton={{
        label: props.cancelLabel,
        onClick: props.onCancel,
      }}
      primaryButton={{
        label: props.confirmLabel,
        onClick: onStartSession,
        disabled: disableIfEmptyPassword,
      }}
    >
      <Select activeIndex={activeAccessSettingIndex} setActiveIndex={setActiveAccessSettingIndex}>
        {options.map((option) => (
          <SelectOption key={option.policy} label={t(option.labelKey)} description={t(option.descriptionKey)} icon={option.icon}>
            {option.policy === "BY_PASSPHRASE" ? (
              <>
                <Input
                  type="password"
                  required
                  placeholder={t("Templates.AccessSettings.Options.By_Passphrase.inputPlaceholder")}
                  input={passwordInput}
                  setInput={setPasswordInput}
                  height="normal"
                />
                <p className="access-settings__hint">{t("Templates.AccessSettings.Options.By_Passphrase.hint")}</p>
              </>
            ) : undefined}
          </SelectOption>
        ))}
      </Select>
    </SimpleModal>
  );
};
