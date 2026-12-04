import {ComponentType, SVGProps} from "react";
import {GeneralSettingsIcon, KeyWithLockIcon, LockClosedIcon, TemplateGalleryIcon} from "components/Icon";
import {Color} from "constants/colors";

export type AdminSectionKey = "Access" | "Providers" | "BoardDefaults" | "Templates";

export type AdminSectionConfig = {
  // localization key below `Admin.`
  key: AdminSectionKey;
  // path below /admin
  path: string;
  color: Color;
  icon: ComponentType<SVGProps<SVGSVGElement>>;
};

export const ADMIN_SECTIONS: Record<AdminSectionKey, AdminSectionConfig> = {
  Access: {key: "Access", path: "access", color: "backlog-blue", icon: LockClosedIcon},
  Providers: {key: "Providers", path: "providers", color: "value-violet", icon: KeyWithLockIcon},
  BoardDefaults: {key: "BoardDefaults", path: "board-defaults", color: "planning-pink", icon: GeneralSettingsIcon},
  Templates: {key: "Templates", path: "templates", color: "poker-purple", icon: TemplateGalleryIcon},
};

export const ADMIN_BASE_PATH = "/admin";
