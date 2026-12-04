import {useCallback} from "react";
import {useTranslation} from "react-i18next";
import {ADMIN_BASE_PATH, ADMIN_SECTIONS} from "../../sections";

export const ADMINISTRATORS_PATH = `${ADMIN_BASE_PATH}/${ADMIN_SECTIONS.Administrators.path}`;
export const ADD_ADMINISTRATOR_PATH = `${ADMINISTRATORS_PATH}/new`;

// state of the navigation from the add page back to the list
export type AdministratorsLocationState = {focusAdminId?: string};

const KNOWN_ACCOUNT_TYPES = ["ANONYMOUS", "GOOGLE", "GITHUB", "MICROSOFT", "AZURE_AD", "APPLE", "OIDC"] as const;
type KnownAccountType = (typeof KNOWN_ACCOUNT_TYPES)[number];

/** Readable name of an account type (e.g. "OpenID Connect" for OIDC); unknown types are shown as sent by the server. */
export const useAccountTypeLabel = () => {
  const {t} = useTranslation();
  return useCallback(
    (accountType: string): string =>
      KNOWN_ACCOUNT_TYPES.includes(accountType as KnownAccountType) ? t(`Admin.Administrators.AccountType.${accountType as KnownAccountType}`) : accountType,
    [t]
  );
};

const USER_ID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** The user id as pasted, without surrounding spaces. */
export const normalizeUserId = (input: string): string => input.trim();

/** Whether the text has the form of a user id (UUID, 8-4-4-4-12 hexadecimal characters). */
export const isUserId = (value: string): boolean => USER_ID_PATTERN.test(value);
