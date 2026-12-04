import {useEffect} from "react";
import {Link, useNavigate} from "react-router";
import {useTranslation} from "react-i18next";
import {useAppDispatch, useAppSelector} from "store";
import {fetchAuthProviders} from "store/features/instanceSettings";
import {ArrowLeftIcon, InfoIcon} from "components/Icon";
import {AdminPageHeader} from "../../components/AdminPageHeader";
import {AdminLiveRegionProvider} from "../../components/AdminLiveRegion";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {AddOidcProviderForm} from "./AddOidcProviderForm";
import {PROVIDERS_PATH, ProvidersLocationState} from "./providerDisplay";
import "../../components/AdminSection.scss";
import "./Providers.scss";

const TITLE_ID = "admin-add-provider-title";

/**
 * Page to add a custom OpenID Connect provider (`/admin/providers/new`), below the sign-in providers.
 * Without an encryption key in the deployment no provider can be added; the page then says why instead of redirecting silently.
 */
export const AddProvider = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const navigate = useNavigate();
  const {status, customProvidersAvailable, redirectUriBase} = useAppSelector((state) => state.instanceSettings.providers);

  // opened via its address: the redirect URL and the availability come with the providers
  useEffect(() => {
    if (status === "idle") {
      dispatch(fetchAuthProviders());
    }
  }, [dispatch, status]);

  const backToList = (state: ProvidersLocationState) => navigate(PROVIDERS_PATH, {state});

  const renderContent = () => {
    if (status === "error") {
      return <AdminLoadError onRetry={() => dispatch(fetchAuthProviders())} />;
    }
    if (status !== "loaded") {
      return <AdminLoading />;
    }
    if (!customProvidersAvailable) {
      return (
        <div className="admin-providers__unavailable">
          <p className="admin-providers__hint">
            <InfoIcon aria-hidden />
            {t("Admin.Providers.customUnavailable")}
          </p>
          <Link to={PROVIDERS_PATH} className="admin-providers__back">
            <ArrowLeftIcon aria-hidden />
            {t("Admin.Providers.backToList")}
          </Link>
        </div>
      );
    }
    return (
      <AddOidcProviderForm
        redirectUriBase={redirectUriBase ?? ""}
        onSaved={(provider) => backToList({focusProviderId: provider.id})}
        onCancel={() => backToList({focusAddButton: true})}
      />
    );
  };

  return (
    <AdminLiveRegionProvider>
      <section className="admin-section" aria-labelledby={TITLE_ID}>
        <AdminPageHeader title={t("Admin.Providers.Form.title")} description={t("Admin.Providers.Form.description")} titleId={TITLE_ID} />
        <div className="admin-section__content">{renderContent()}</div>
      </section>
    </AdminLiveRegionProvider>
  );
};
