import {ComponentType, SVGProps} from "react";
import {useTranslation} from "react-i18next";
import {AdminProviderDto} from "store/features/instanceSettings";
import {LockClosedIcon, WarningIcon} from "components/Icon";
import {AdminSettingRow} from "../../components/AdminSettingRow";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {providerName, providerSwitchId, UNESCAPED} from "./providerDisplay";

type ProviderRowProps = {
  provider: AdminProviderDto;
  icon: ComponentType<SVGProps<SVGSVGElement>>;
  // a change of the switch is being saved
  pending: boolean;
  // translated message of the last failed change of the switch
  error?: string;
  // a confirmed removal is running
  removing: boolean;
  // shown at the locked switch while the removal is running
  removingReason?: string;
  // translated message of the last failed removal
  removalError?: string;
  onToggle: (enabled: boolean) => void;
  onRemove: () => void;
};

/**
 * A provider of the list: icon, name, switch and (for custom providers) "Remove", with badges for its origin and state below.
 * The provider the admin is signed in with has no switch, because turning it off would end the own session;
 * it is marked with a badge instead and can't be removed.
 */
export const ProviderRow = ({provider, icon: Icon, pending, error, removing, removingReason, removalError, onToggle, onRemove}: ProviderRowProps) => {
  const {t} = useTranslation();
  const name = providerName(provider);
  const switchId = providerSwitchId(provider.id);
  const removeId = `${switchId}-remove`;
  const lockedReasonId = `${switchId}-remove-locked`;
  const removalErrorId = `${switchId}-remove-error`;
  const custom = provider.source === "DATABASE";
  const statusMessage = provider.statusMessage ?? t("Admin.Providers.statusError");

  return (
    <li className="admin-provider-row">
      <Icon className="admin-provider-row__icon" aria-hidden />
      {provider.current ? (
        <>
          <div className="admin-provider-row__text">
            <span className="admin-provider-row__name">{name}</span>
          </div>
          <div className="admin-provider-row__control">
            <AdminStatusBadge variant="locked">{t("Admin.Providers.youUseThis")}</AdminStatusBadge>
          </div>
        </>
      ) : (
        <AdminSettingRow
          id={switchId}
          label={name}
          checked={provider.enabled}
          pending={pending}
          error={error}
          lockedReason={removing ? removingReason : undefined}
          onToggle={onToggle}
        />
      )}
      {custom && (
        <div className="admin-provider-row__action">
          <button
            id={removeId}
            type="button"
            className="admin-provider-row__remove"
            aria-label={t("Admin.Providers.remove", {name, ...UNESCAPED})}
            aria-disabled={provider.current || removing || undefined}
            aria-busy={removing || undefined}
            aria-describedby={[provider.current && lockedReasonId, removalError && removalErrorId].filter(Boolean).join(" ") || undefined}
            onClick={() => {
              if (!provider.current && !removing) onRemove();
            }}
          >
            {t("Admin.Providers.removeAction")}
          </button>
        </div>
      )}
      <div className="admin-provider-row__meta">
        <span className="admin-provider-row__badges">
          {provider.source === "DEPLOYMENT" && <AdminStatusBadge>{t("Admin.Providers.deployment")}</AdminStatusBadge>}
          {provider.enabled ? (
            <AdminStatusBadge variant="success">{t("Admin.Providers.active")}</AdminStatusBadge>
          ) : (
            <AdminStatusBadge>{t("Admin.Providers.disabled")}</AdminStatusBadge>
          )}
          {provider.status === "ERROR" && (
            <AdminStatusBadge variant="danger" icon={WarningIcon}>
              {t("Admin.Providers.error")}
            </AdminStatusBadge>
          )}
        </span>
        {provider.status === "ERROR" && <span className="admin-provider-row__status-message">{statusMessage}</span>}
        {custom && provider.current && (
          <p id={lockedReasonId} className="admin-provider-row__reason">
            <LockClosedIcon className="admin-provider-row__inline-icon" aria-hidden />
            {t("Admin.Providers.cannotRemoveOwn")}
          </p>
        )}
        {removalError && (
          <p id={removalErrorId} className="admin-provider-row__error">
            <WarningIcon className="admin-provider-row__inline-icon" aria-hidden />
            {removalError}
          </p>
        )}
      </div>
    </li>
  );
};
