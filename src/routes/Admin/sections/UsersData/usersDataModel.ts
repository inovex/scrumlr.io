import {useCallback} from "react";
import {useTranslation} from "react-i18next";
import {ApiError} from "api/apiError";
import {BackupNotice, BoardRole} from "types/adminUsers";
import {ADMIN_BASE_PATH, ADMIN_SECTIONS} from "../../sections";
import {useAccountTypeLabel} from "../Administrators/adminUsers";

export const USERS_DATA_PATH = `${ADMIN_BASE_PATH}/${ADMIN_SECTIONS.UsersData.path}`;
export const userDetailPath = (id: string) => `${USERS_DATA_PATH}/${encodeURIComponent(id)}`;
export const deleteUserPath = (id: string) => `${userDetailPath(id)}/delete`;
// the page of a board in the administration
export const adminBoardPath = (id: string) => `${ADMIN_BASE_PATH}/boards/${encodeURIComponent(id)}`;
export const ADMINISTRATORS_PATH = `${ADMIN_BASE_PATH}/${ADMIN_SECTIONS.Administrators.path}`;

/**
 * State handed from the search to the page of a person and on to the deletion page.
 * `sharedName` tells whether the search found other people with the same name; if it is unknown
 * (e.g. the page was opened by its address), the deletion asks for the safe confirmation with the end of the id.
 */
export type UsersDataLocationState = {sharedName?: boolean};

export const sharedNameOf = (state: unknown): boolean | undefined => {
  const value = (state as UsersDataLocationState | null)?.sharedName;
  return typeof value === "boolean" ? value : undefined;
};

// names and typed values are shown by React, which escapes them; i18next must not escape them a second time
export const UNESCAPED = {interpolation: {escapeValue: false}};

export const TICKET_REF_MAX_LENGTH = 64;

// the reference sent to the server: without surrounding spaces, an empty one is left out
export const normalizeTicketRef = (value: string): string | undefined => value.trim() || undefined;

export const isTicketRefTooLong = (value: string) => value.trim().length > TICKET_REF_MAX_LENGTH;

/** A user id shortened to its first and last four characters, e.g. "9b1e…44aa". */
export const shortUserId = (id: string): string => (id.length > 9 ? `${id.slice(0, 4)}…${id.slice(-4)}` : id);

/** The last four characters of a user id, which tell apart people with the same name. */
export const userIdEnd = (id: string): string => id.slice(-4);

export const errorCodeOf = (error: unknown): string | undefined => (error instanceof ApiError ? error.code : undefined);

/** Texts shared by the pages of the section. */
export const useUsersDataTexts = () => {
  const {t, i18n} = useTranslation();
  const accountTypeLabel = useAccountTypeLabel();

  // e.g. "12 Mar 2025"
  const formatDate = useCallback(
    (iso: string, options: Intl.DateTimeFormatOptions = {dateStyle: "medium"}) => {
      const date = new Date(iso);
      if (Number.isNaN(date.getTime())) return iso;
      try {
        return new Intl.DateTimeFormat(i18n.language, options).format(date);
      } catch {
        return date.toLocaleDateString();
      }
    },
    [i18n.language]
  );

  // account type, the guest without account is named as such
  const accountLabel = useCallback((accountType: string) => (accountType === "ANONYMOUS" ? t("Admin.UsersData.guest") : accountTypeLabel(accountType)), [t, accountTypeLabel]);

  const roleLabel = useCallback((role: BoardRole | string) => (["OWNER", "MODERATOR", "PARTICIPANT"].includes(role) ? t(`Admin.UsersData.Role.${role as BoardRole}`) : role), [t]);

  // the server names the text of the notice; unknown keys fall back to the general notice
  const backupNoticeText = useCallback(
    (notice: BackupNotice) => {
      if (notice.key === "Admin.UsersData.backupNotice.withDays" && typeof notice.days === "number") {
        return t("Admin.UsersData.backupNotice.withDays", {count: notice.days, days: notice.days});
      }
      return t("Admin.UsersData.backupNotice.general");
    },
    [t]
  );

  return {formatDate, accountLabel, roleLabel, backupNoticeText};
};
