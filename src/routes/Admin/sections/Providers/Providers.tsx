import {useEffect, useRef, useState} from "react";
import {Link, useLocation, useNavigate} from "react-router";
import {useTranslation} from "react-i18next";
import {useStore} from "react-redux";
import {ApplicationState, useAppDispatch, useAppSelector} from "store";
import {AdminProviderDto, deleteAuthProvider, fetchAuthProviders, fetchInstanceSettings, setAuthProviderEnabled} from "store/features/instanceSettings";
import {AppleIcon, AzureIcon, GitHubIcon, GoogleIcon, InfoIcon, MicrosoftIcon, OpenIDIcon, ParticipantIcon, PlusIcon, TrashIcon, WarningIcon} from "components/Icon";
import {Button} from "components/Button";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {focusOnceDialogClosed} from "../../components/focusOnceDialogClosed";
import {ADMIN_ACCENT_COLOR, ADMIN_SECTIONS, adminSectionPath} from "../../sections";
import {ADD_PROVIDER_PATH, ProvidersLocationState, providerErrorKey, providerName, providerSwitchId, UNESCAPED} from "./providerDisplay";
import {ProviderRow} from "./ProviderRow";
import "./Providers.scss";

const PROVIDER_ICONS: Record<string, typeof OpenIDIcon> = {
  GOOGLE: GoogleIcon,
  GITHUB: GitHubIcon,
  MICROSOFT: MicrosoftIcon,
  AZURE_AD: AzureIcon,
  APPLE: AppleIcon,
  OIDC: OpenIDIcon,
};

const ADD_BUTTON_ID = "admin-providers-add";
const TITLE_ID = "admin-section-Providers";
const BUILT_IN_TITLE_ID = "admin-providers-built-in";
const CUSTOM_TITLE_ID = "admin-providers-custom";

// state of a removal that was confirmed in the dialog: running, or the error code of the rejection
type Removal = "pending" | string;

/**
 * Cards of the sign-in providers with a status summary and warnings.
 * Rendered inside the page, so results can be announced in the live region of the page.
 */
const ProviderList = ({focusProviderId}: {focusProviderId?: string}) => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const announce = useAdminAnnounce();
  const {status, items, pending, errors, customProvidersAvailable} = useAppSelector((state) => state.instanceSettings.providers);
  const settingsStatus = useAppSelector((state) => state.instanceSettings.status);
  const anonymousLoginEnabled = useAppSelector((state) => state.instanceSettings.settings.anonymousLoginEnabled) === true;

  const [providerToRemove, setProviderToRemove] = useState<AdminProviderDto | null>(null);
  const [removals, setRemovals] = useState<Record<string, Removal>>({});

  // a provider that was just added gets the focus once the list was loaded again with it
  const reloaded = useRef(false);
  const focusHandled = useRef(false);
  useEffect(() => {
    if (status === "loading") reloaded.current = true;
    if (!focusProviderId || focusHandled.current || !reloaded.current || status !== "loaded") return;
    focusHandled.current = true;
    document.getElementById(providerSwitchId(focusProviderId))?.focus();
  }, [focusProviderId, status, items]);

  const setRemoval = (id: string, removal?: Removal) =>
    setRemovals((previous) => {
      const next = {...previous};
      if (removal) next[id] = removal;
      else delete next[id];
      return next;
    });

  const toggle = (provider: AdminProviderDto, enabled: boolean) => {
    // the provider may be gone in a moment, so it is not changed while its removal is running
    if (removals[provider.id] === "pending") return;
    // a new change replaces the result of a failed removal
    setRemoval(provider.id);
    dispatch(setAuthProviderEnabled({id: provider.id, enabled}));
  };

  // the dialog returns the focus to where it was once it is gone, so the focus is moved after it was closed
  const [focusAfterDialog, setFocusAfterDialog] = useState<string | null>(null);
  useEffect(() => {
    if (providerToRemove || !focusAfterDialog) return;
    focusOnceDialogClosed(() => document.getElementById(focusAfterDialog));
    setFocusAfterDialog(null);
  }, [providerToRemove, focusAfterDialog]);

  const closeRemoveDialog = (focusId: string) => {
    setProviderToRemove(null);
    setFocusAfterDialog(focusId);
  };

  const remove = (provider: AdminProviderDto) => {
    const name = providerName(provider);
    setProviderToRemove(null);
    setRemoval(provider.id, "pending");
    dispatch(deleteAuthProvider(provider.id))
      .unwrap()
      .then(() => {
        setRemoval(provider.id);
        announce(t("Admin.Providers.removed", {name, ...UNESCAPED}));
        // the row is gone, so the focus goes back to the top of the page
        focusOnceDialogClosed(() => document.getElementById(TITLE_ID));
      })
      .catch((code: string) => {
        setRemoval(provider.id, code);
        announce(t("Admin.Status.failed", {label: name, error: t(providerErrorKey(code)), ...UNESCAPED}));
      });
  };

  const disableInstead = (provider: AdminProviderDto) => {
    closeRemoveDialog(providerSwitchId(provider.id));
    toggle(provider, false);
  };

  if (status === "error") {
    return <AdminLoadError onRetry={() => dispatch(fetchAuthProviders())} />;
  }
  if (status !== "loaded") {
    return <AdminLoading />;
  }

  const builtInProviders = items.filter((provider) => provider.source !== "DATABASE");
  const customProviders = items.filter((provider) => provider.source === "DATABASE");
  const activeProviders = items.filter((provider) => provider.enabled).length;
  const brokenProviders = items.filter((provider) => provider.enabled && provider.status === "ERROR");
  // like the server, only providers that can be used count as a way to sign in
  const workingMethods = items.filter((provider) => provider.enabled && provider.status === "OK").length + (anonymousLoginEnabled ? 1 : 0);
  const onlyOneMethod = settingsStatus === "loaded" && workingMethods <= 1;

  const renderProvider = (provider: AdminProviderDto) => {
    const removal = removals[provider.id];
    const removalError = removal && removal !== "pending" ? t(providerErrorKey(removal)) : undefined;
    const errorCode = errors[provider.id];
    return (
      <ProviderRow
        key={provider.id}
        provider={provider}
        icon={PROVIDER_ICONS[provider.type] ?? OpenIDIcon}
        // a running removal is not shown as a change of the switch
        pending={!!pending[provider.id] && !removal}
        error={errorCode && !removal ? t(providerErrorKey(errorCode)) : undefined}
        removing={removal === "pending"}
        removingReason={removal === "pending" ? t("Admin.Providers.removing") : undefined}
        removalError={removalError}
        onToggle={(enabled) => toggle(provider, enabled)}
        onRemove={() => setProviderToRemove(provider)}
      />
    );
  };

  const renderAnonymousRow = () => (
    <li className="admin-provider-row">
      <ParticipantIcon className="admin-provider-row__icon" aria-hidden />
      <div className="admin-provider-row__text">
        <span className="admin-provider-row__name">{t("Admin.Providers.anonymous")}</span>
      </div>
      <div className="admin-provider-row__meta">
        <span className={anonymousLoginEnabled ? "admin-provider-row__state admin-provider-row__state--on" : "admin-provider-row__state"}>
          {anonymousLoginEnabled ? t("Admin.Providers.anonymousAllowed") : t("Admin.Providers.anonymousNotAllowed")}
        </span>
        <Link className="admin-provider-row__link" to={adminSectionPath(ADMIN_SECTIONS.Access)}>
          {t("Admin.Providers.changeInAccess")}
        </Link>
      </div>
    </li>
  );

  const renderCustomHint = () => {
    if (!customProvidersAvailable) {
      return (
        <p className="admin-providers__hint">
          <InfoIcon aria-hidden />
          {t("Admin.Providers.customUnavailable")}
        </p>
      );
    }
    if (customProviders.length === 0) {
      return <p className="admin-providers__hint">{t("Admin.Providers.customEmpty")}</p>;
    }
    return null;
  };

  return (
    <>
      <p className="admin-providers__summary">{t("Admin.Providers.summary", {active: activeProviders, count: items.length})}</p>

      {(onlyOneMethod || brokenProviders.length > 0) && (
        <div className="admin-providers__warning">
          <WarningIcon className="admin-providers__warning-icon" aria-hidden />
          <div className="admin-providers__warning-text">
            {brokenProviders.map((provider) => (
              <p key={provider.id}>{t("Admin.Providers.notWorking", {name: providerName(provider), ...UNESCAPED})}</p>
            ))}
            {onlyOneMethod && <p>{t("Admin.Providers.onlyOneMethod")}</p>}
          </div>
        </div>
      )}

      <div role="group" aria-labelledby={BUILT_IN_TITLE_ID}>
        <AdminCard title={<span id={BUILT_IN_TITLE_ID}>{t("Admin.Providers.builtIn")}</span>}>
          {items.length === 0 && <p className="admin-providers__hint">{t("Admin.Providers.empty")}</p>}
          <ul className="admin-providers__list">
            {builtInProviders.map(renderProvider)}
            {settingsStatus === "loaded" && renderAnonymousRow()}
          </ul>
        </AdminCard>
      </div>

      <div role="group" aria-labelledby={CUSTOM_TITLE_ID}>
        <AdminCard title={<span id={CUSTOM_TITLE_ID}>{t("Admin.Providers.custom")}</span>}>
          {renderCustomHint()}
          {customProviders.length > 0 && <ul className="admin-providers__list">{customProviders.map(renderProvider)}</ul>}
        </AdminCard>
      </div>

      {providerToRemove && (
        <ConfirmationDialog
          title={t("Admin.Providers.confirmRemoveTitle", {name: providerName(providerToRemove), ...UNESCAPED})}
          text={t("Admin.Providers.confirmRemoveText")}
          icon={TrashIcon}
          warning
          variant="danger"
          onAccept={() => remove(providerToRemove)}
          onAcceptLabel={t("Admin.Providers.removeAccept")}
          onDecline={() => closeRemoveDialog(`${providerSwitchId(providerToRemove.id)}-remove`)}
          onDeclineLabel={t("ConfirmationDialog.cancel")}
          // disabling keeps the provider and its configuration
          onExtraOption={providerToRemove.enabled ? () => disableInstead(providerToRemove) : undefined}
          onExtraOptionLabel={t("Admin.Providers.disableInstead")}
        />
      )}
    </>
  );
};

/**
 * Sign-in providers: built-in and custom OpenID Connect providers with their state, switches and removal,
 * and the way to the page that adds a custom provider.
 */
export const Providers = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const store = useStore<ApplicationState>();
  const navigate = useNavigate();
  const locationState = useLocation().state as ProvidersLocationState | null;
  const customProvidersAvailable = useAppSelector((state) => state.instanceSettings.providers.customProvidersAvailable);
  const settingsStatus = useAppSelector((state) => state.instanceSettings.status);

  // providers can change outside of this page (deployment), so they are loaded whenever the page is opened,
  // unless a request is already running
  useEffect(() => {
    if (store.getState().instanceSettings.providers.status !== "loading") {
      dispatch(fetchAuthProviders());
    }
  }, [dispatch, store]);

  // the anonymous sign-in row and the warnings need the instance settings
  useEffect(() => {
    if (settingsStatus === "idle") {
      dispatch(fetchInstanceSettings());
    }
  }, [dispatch, settingsStatus]);

  // back from the page to add a provider without saving: the focus returns to where the admin left
  const addFocusHandled = useRef(false);
  useEffect(() => {
    if (!locationState?.focusAddButton || addFocusHandled.current || !customProvidersAvailable) return;
    addFocusHandled.current = true;
    document.getElementById(ADD_BUTTON_ID)?.focus();
  }, [locationState, customProvidersAvailable]);

  const addButton = customProvidersAvailable ? (
    <Button id={ADD_BUTTON_ID} color={ADMIN_ACCENT_COLOR} icon={<PlusIcon />} iconPosition="left" onClick={() => navigate(ADD_PROVIDER_PATH)}>
      {t("Admin.Providers.add")}
    </Button>
  ) : undefined;

  return (
    <AdminSection section="Providers" actions={addButton}>
      <ProviderList focusProviderId={locationState?.focusProviderId} />
    </AdminSection>
  );
};
