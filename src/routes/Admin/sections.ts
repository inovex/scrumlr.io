import {ComponentType, SVGProps} from "react";
import {FileDefaultIcon, GeneralSettingsIcon, KeyWithLockIcon, LockClosedIcon, MultipleUserIcon, ParticipantIcon, TemplateGalleryIcon} from "components/Icon";
import {Color} from "constants/colors";

export type AdminSectionKey = "Providers" | "Access" | "BoardDefaults" | "Templates" | "Administrators" | "UsersData" | "AuditLog";

// groups of the navigation, localization key below `Admin.Navigation.`
export type AdminSectionGroup = "signIn" | "boards" | "management";

export type AdminSectionConfig = {
  // localization key below `Admin.`
  key: AdminSectionKey;
  // path below /admin
  path: string;
  group: AdminSectionGroup;
  icon: ComponentType<SVGProps<SVGSVGElement>>;
};

// the whole administration uses one accent color; other colors only carry a meaning (e.g. destructive actions)
export const ADMIN_ACCENT_COLOR: Color = "backlog-blue";

// in the order of the navigation
export const ADMIN_SECTIONS: Record<AdminSectionKey, AdminSectionConfig> = {
  Providers: {key: "Providers", path: "providers", group: "signIn", icon: KeyWithLockIcon},
  Access: {key: "Access", path: "access", group: "signIn", icon: LockClosedIcon},
  BoardDefaults: {key: "BoardDefaults", path: "board-defaults", group: "boards", icon: GeneralSettingsIcon},
  Templates: {key: "Templates", path: "templates", group: "boards", icon: TemplateGalleryIcon},
  Administrators: {key: "Administrators", path: "administrators", group: "management", icon: MultipleUserIcon},
  UsersData: {key: "UsersData", path: "users", group: "management", icon: ParticipantIcon},
  AuditLog: {key: "AuditLog", path: "audit", group: "management", icon: FileDefaultIcon},
};

export const ADMIN_SECTION_GROUPS: AdminSectionGroup[] = ["signIn", "boards", "management"];

export const ADMIN_BASE_PATH = "/admin";

export const adminSectionPath = (section: AdminSectionConfig) => `${ADMIN_BASE_PATH}/${section.path}`;
