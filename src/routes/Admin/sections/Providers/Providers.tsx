import {useEffect, useState} from "react";
import {Link} from "react-router";
import {useTranslation} from "react-i18next";
import {useStore} from "react-redux";
import {ApplicationState, useAppDispatch, useAppSelector} from "store";
import {AdminProviderDto, deleteAuthProvider, fetchAuthProviders, fetchInstanceSettings, setAuthProviderEnabled} from "store/features/instanceSettings";
import {AppleIcon, AzureIcon, GitHubIcon, GoogleIcon, InfoIcon, MicrosoftIcon, OpenIDIcon, ParticipantIcon, PlusIcon, TrashIcon} from "components/Icon";
import {Button} from "components/Button";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {TranslationKey} from "utils/i18n";
import {AdminSection} from "../../components/AdminSection";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {AdminSwitch} from "../../components/AdminSwitch";
import {ADMIN_ACCENT_COLOR, ADMIN_BASE_PATH, ADMIN_SECTIONS} from "../../sections";
import {AddOidcProviderForm} from "./AddOidcProviderForm";
import "./Providers.scss";

// product names are not translated
const PROVIDER_TYPES: Record<string, {name: string; icon: typeof OpenIDIcon}> = {
  GOOGLE: {name: "Google", icon: GoogleIcon},
  GITHUB: {name: "GitHub", icon: GitHubIcon},
  MICROSOFT: {name: "Microsoft", icon: MicrosoftIcon},
  AZURE_AD: {name: "Microsoft Entra ID", icon: AzureIcon},
  APPLE: {name: "Apple", icon: AppleIcon},
  OIDC: {name: "OpenID Connect", icon: OpenIDIcon},
};

// rejections of switching a provider on or off and of removing it
const PROVIDER_ERROR_KEYS: Partial<Record<string, TranslationKey>> = {
  NO_LOGIN_METHOD: "Admin.Error.noLoginMethod",
  SELF_LOCKOUT: "Admin.Error.selfLockout",
};

const ADD_BUTTON_ID = "admin-providers-add";

// user provided names are escaped by React, i18next must not escape them as well
const UNESCAPED = {interpolation: {escapeValue: false}};

const providerName = (provider: AdminProviderDto) => provider.displayName ?? PROVIDER_TYPES[provider.type]?.name ?? provider.type;

const hostOf = (url?: string) => {
  try {
    return url ? new URL(url).host : undefined;
  } catch {
    return undefined;
  }
};

export const Providers = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const store = useStore<ApplicationState>();
  const {status, items, pending, errors, customProvidersAvailable, redirectUriBase} = useAppSelector((state) => state.instanceSettings.providers);
  const settingsStatus = useAppSelector((state) => state.instanceSettings.status);
  const anonymousLoginEnabled = useAppSelector((state) => state.instanceSettings.settings.anonymousLoginEnabled);

  const [formOpen, setFormOpen] = useState(false);
  // the add button is only rendered while the form is closed, so the focus is returned after the next render
  const [focusAddButton, setFocusAddButton] = useState(false);
  const [providerToRemove, setProviderToRemove] = useState<AdminProviderDto | null>(null);

  // providers can change outside of this page (deployment), so they are loaded whenever the section is opened,
  // unless a request is already running (the admin page loads them when it is opened without a section)
  useEffect(() => {
    if (store.getState().instanceSettings.providers.status !== "loading") {
      dispatch(fetchAuthProviders());
    }
  }, [dispatch, store]);

  // the anonymous sign-in row needs the instance settings
  useEffect(() => {
    if (settingsStatus === "idle") {
      dispatch(fetchInstanceSettings());
    }
  }, [dispatch, settingsStatus]);

  useEffect(() => {
    if (focusAddButton && !formOpen) {
      document.getElementById(ADD_BUTTON_ID)?.focus();
      setFocusAddButton(false);
    }
  }, [focusAddButton, formOpen]);

  const closeForm = () => {
    setFormOpen(false);
    setFocusAddButton(true);
  };

  const removeProvider = (provider: AdminProviderDto) => {
    setProviderToRemove(null);
    dispatch(deleteAuthProvider(provider.id));
  };

  const renderProvider = (provider: AdminProviderDto) => {
    const Icon = PROVIDER_TYPES[provider.type]?.icon ?? OpenIDIcon;
    const name = providerName(provider);
    const switchId = `admin-provider-${provider.id}`;
    const detailsId = `${switchId}-details`;
    const custom = provider.source === "DATABASE";
    const errorCode = errors[provider.id];

    const details = [
      provider.source === "DEPLOYMENT" && t("Admin.Providers.configuredByDeployment"),
      custom && hostOf(provider.discoveryUrl),
      custom && provider.hasClientSecret && t("Admin.Providers.secretStored"),
      provider.status === "ERROR" && (provider.statusMessage ?? t("Admin.Providers.statusError")),
    ].filter((detail): detail is string => !!detail);

    return (
      <li key={provider.id} className="admin-providers__item">
        <Icon className="admin-providers__icon" aria-hidden />
        <div className="admin-providers__body">
          <AdminSwitch
            id={switchId}
            label={name}
            checked={provider.enabled}
            pending={!!pending[provider.id]}
            // the server refuses to lock the admin out; the reason is part of the description
            inactive={provider.current}
            describedById={detailsId}
            error={errorCode ? t(PROVIDER_ERROR_KEYS[errorCode] ?? "Admin.Error.save") : undefined}
            onToggle={(enabled) => dispatch(setAuthProviderEnabled({id: provider.id, enabled}))}
          />
          <p id={detailsId} className="admin-providers__details">
            {details.map((detail) => (
              <span key={detail} className="admin-providers__detail">
                {detail}
              </span>
            ))}
            {provider.current && <span className="admin-providers__current">{t("Admin.Providers.youUseThis")}</span>}
          </p>
        </div>
        {custom && (
          <button
            type="button"
            className="admin-providers__icon-button"
            aria-label={t("Admin.Providers.remove", {name, ...UNESCAPED})}
            title={t("Admin.Providers.remove", {name, ...UNESCAPED})}
            onClick={() => setProviderToRemove(provider)}
          >
            <TrashIcon aria-hidden />
          </button>
        )}
      </li>
    );
  };

  const renderAnonymousRow = () => (
    <li className="admin-providers__item">
      <ParticipantIcon className="admin-providers__icon" aria-hidden />
      <div className="admin-providers__text">
        <span className="admin-providers__name">{t("Admin.Providers.anonymous")}</span>
        <span className="admin-providers__detail">
          {anonymousLoginEnabled === true ? t("Admin.Providers.anonymousAllowed") : t("Admin.Providers.anonymousNotAllowed")} ·{" "}
          <Link to={`${ADMIN_BASE_PATH}/${ADMIN_SECTIONS.Access.path}`}>{t("Admin.Providers.changeInAccess")}</Link>
        </span>
      </div>
    </li>
  );

  const renderAddProvider = () => {
    if (!customProvidersAvailable) {
      return (
        <p className="admin-section__info">
          <InfoIcon aria-hidden />
          {t("Admin.Providers.customUnavailable")}
        </p>
      );
    }
    if (formOpen) {
      return <AddOidcProviderForm redirectUriBase={redirectUriBase ?? ""} onSaved={closeForm} onCancel={closeForm} />;
    }
    return (
      <div className="admin-providers__actions">
        <Button id={ADD_BUTTON_ID} color={ADMIN_ACCENT_COLOR} icon={<PlusIcon />} iconPosition="left" onClick={() => setFormOpen(true)}>
          {t("Admin.Providers.add")}
        </Button>
      </div>
    );
  };

  const renderContent = () => {
    if (status === "error") {
      return <AdminLoadError onRetry={() => dispatch(fetchAuthProviders())} />;
    }
    if (status !== "loaded") {
      return <AdminLoading />;
    }

    const builtInProviders = items.filter((provider) => provider.source !== "DATABASE");
    const customProviders = items.filter((provider) => provider.source === "DATABASE");

    return (
      <>
        <div role="group" aria-labelledby="admin-providers-built-in">
          <h3 id="admin-providers-built-in" className="admin-section__group-title">
            {t("Admin.Providers.builtIn")}
          </h3>
          {builtInProviders.length === 0 && <p className="admin-section__hint">{t("Admin.Providers.empty")}</p>}
          <ul className="settings-dialog__group admin-providers__list">
            {builtInProviders.map(renderProvider)}
            {settingsStatus === "loaded" && renderAnonymousRow()}
          </ul>
        </div>
        <div role="group" aria-labelledby="admin-providers-custom">
          <h3 id="admin-providers-custom" className="admin-section__group-title">
            {t("Admin.Providers.custom")}
          </h3>
          {customProviders.length === 0 ? (
            <p className="admin-section__hint">{t("Admin.Providers.customEmpty")}</p>
          ) : (
            <ul className="settings-dialog__group admin-providers__list">{customProviders.map(renderProvider)}</ul>
          )}
          {renderAddProvider()}
        </div>
        {providerToRemove && (
          <ConfirmationDialog
            title={t("Admin.Providers.confirmRemoveTitle", {name: providerName(providerToRemove), ...UNESCAPED})}
            text={t("Admin.Providers.confirmRemoveText")}
            onAccept={() => removeProvider(providerToRemove)}
            onAcceptLabel={t("Admin.Providers.removeAccept")}
            onDecline={() => setProviderToRemove(null)}
            onDeclineLabel={t("ConfirmationDialog.cancel")}
            icon={TrashIcon}
            warning
          />
        )}
      </>
    );
  };

  return <AdminSection section="Providers">{renderContent()}</AdminSection>;
};
