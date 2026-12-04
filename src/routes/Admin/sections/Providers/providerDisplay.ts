import {AdminProviderDto} from "store/features/instanceSettings";
import {TranslationKey} from "utils/i18n";
import {ADMIN_SECTIONS, adminSectionPath} from "../../sections";

export const PROVIDERS_PATH = adminSectionPath(ADMIN_SECTIONS.Providers);
// path of the page to add a custom provider, below the providers
export const ADD_PROVIDER_SUB_PATH = "new";
export const ADD_PROVIDER_PATH = `${PROVIDERS_PATH}/${ADD_PROVIDER_SUB_PATH}`;

/** Passed to the list of providers when coming back from the page to add a provider. */
export type ProvidersLocationState = {
  // saved: the row of the new provider gets the focus
  focusProviderId?: string;
  // cancelled: the button to add a provider gets the focus again
  focusAddButton?: boolean;
};

// product names are not translated
const PROVIDER_NAMES: Record<string, string> = {
  GOOGLE: "Google",
  GITHUB: "GitHub",
  MICROSOFT: "Microsoft",
  AZURE_AD: "Microsoft Entra ID",
  APPLE: "Apple",
  OIDC: "OpenID Connect",
};

export const providerName = (provider: AdminProviderDto) => provider.displayName ?? PROVIDER_NAMES[provider.type] ?? provider.type;

export const providerSwitchId = (id: string) => `admin-provider-${id}`;

// rejections of switching a provider on or off and of removing it
const PROVIDER_ERROR_KEYS: Partial<Record<string, TranslationKey>> = {
  NO_LOGIN_METHOD: "Admin.Error.noLoginMethod",
  SELF_LOCKOUT: "Admin.Error.selfLockout",
};

export const providerErrorKey = (code: string): TranslationKey => PROVIDER_ERROR_KEYS[code] ?? "Admin.Error.save";

// user provided names are escaped by React, i18next must not escape them as well
export const UNESCAPED = {interpolation: {escapeValue: false}};
