import {useEffect} from "react";
import {Link} from "react-router";
import {useTranslation} from "react-i18next";
import {useAppDispatch, useAppSelector} from "store";
import {AdminProviderDto, fetchAuthProviders, fetchInstanceSettings} from "store/features/instanceSettings";
import {AppleIcon, AzureIcon, GitHubIcon, GoogleIcon, MicrosoftIcon, OpenIDIcon, ParticipantIcon} from "components/Icon";
import {AdminSection} from "../../components/AdminSection";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {ADMIN_BASE_PATH, ADMIN_SECTIONS} from "../../sections";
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

export const Providers = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const {status, items} = useAppSelector((state) => state.instanceSettings.providers);
  const settingsStatus = useAppSelector((state) => state.instanceSettings.status);
  const anonymousLoginEnabled = useAppSelector((state) => state.instanceSettings.settings.anonymousLoginEnabled);

  // providers can change outside of this page (deployment), so they are loaded whenever the section is opened
  useEffect(() => {
    dispatch(fetchAuthProviders());
  }, [dispatch]);

  // the anonymous sign-in row needs the instance settings
  useEffect(() => {
    if (settingsStatus === "idle") {
      dispatch(fetchInstanceSettings());
    }
  }, [dispatch, settingsStatus]);

  const renderProvider = (provider: AdminProviderDto) => {
    const type = PROVIDER_TYPES[provider.type] ?? {name: provider.type, icon: OpenIDIcon};
    const Icon = type.icon;
    const details = [
      provider.source === "DEPLOYMENT" && t("Admin.Providers.configuredByDeployment"),
      !provider.enabled && t("Admin.Providers.disabled"),
      provider.status === "ERROR" && (provider.statusMessage ?? t("Admin.Providers.statusError")),
    ].filter((detail): detail is string => !!detail);

    return (
      <li key={provider.id} className="admin-providers__item">
        <Icon className="admin-providers__icon" aria-hidden />
        <div className="admin-providers__text">
          <span className="admin-providers__name">{provider.displayName ?? type.name}</span>
          {details.map((detail) => (
            <span key={detail} className="admin-providers__detail">
              {detail}
            </span>
          ))}
          {provider.current && <span className="admin-providers__current">{t("Admin.Providers.youUseThis")}</span>}
        </div>
      </li>
    );
  };

  const renderContent = () => {
    if (status === "error") {
      return <AdminLoadError onRetry={() => dispatch(fetchAuthProviders())} />;
    }
    if (status !== "loaded") {
      return <AdminLoading />;
    }

    return (
      <>
        {items.length === 0 && <p className="admin-section__hint">{t("Admin.Providers.empty")}</p>}
        <ul className="settings-dialog__group admin-providers__list">
          {items.map(renderProvider)}
          {settingsStatus === "loaded" && (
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
          )}
        </ul>
        <p className="admin-section__hint">{t("Admin.Providers.readOnlyHint")}</p>
      </>
    );
  };

  return <AdminSection section="Providers">{renderContent()}</AdminSection>;
};
