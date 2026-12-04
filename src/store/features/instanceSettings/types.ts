import {TemplateColumn} from "store/features/templateColumns/types";
import {Template} from "store/features/templates/types";

export type InstanceSettingKey =
  | "anonymousLoginEnabled"
  | "anonymousBoardCreationEnabled"
  | "anonymousJoinEnabled"
  | "anonymousCustomTemplatesEnabled"
  | "anonymousHistoryEnabled"
  | "boardDefaultAccessPolicy"
  | "boardDefaultShowAuthors"
  | "boardDefaultShowNotesOfOtherUsers"
  | "boardDefaultShowNoteReactions"
  | "boardDefaultAllowStacking"
  | "allowedAccessPolicies";

export type InstanceSettingValue = boolean | string | string[];

export type InstanceSettings = Partial<Record<InstanceSettingKey, InstanceSettingValue>>;

// as retrieved from and sent to the backend (GET/PUT /admin/settings)
export type AdminSettingsDto = {settings: InstanceSettings};

export type AuthProviderSource = "DEPLOYMENT" | "DATABASE";

export type AdminProviderDto = {
  id: string;
  type: string;
  displayName: string | null;
  source: AuthProviderSource;
  enabled: boolean;
  status: "OK" | "ERROR";
  statusMessage?: string;
  current: boolean;
  discoveryUrl?: string;
  clientId?: string;
  hasClientSecret?: boolean;
};

// GET /admin/providers
export type AdminProvidersDto = {
  customProvidersAvailable: boolean;
  redirectUriBase: string;
  providers: AdminProviderDto[];
};

// POST /admin/providers
export type CreateAuthProviderRequest = {
  id: string;
  displayName: string;
  discoveryUrl: string;
  clientId: string;
  clientSecret: string;
  scopes?: string;
  enabled?: boolean;
};

// POST /admin/providers/test
export type DiscoveryTestResult = {ok: true; issuer: string} | {ok: false; error: string};

// POST /admin/templates, PUT /admin/templates/{id}
export type InstanceTemplateRequest = {
  template: Pick<Template, "name" | "description">;
  columns: Omit<TemplateColumn, "id" | "template">[];
};

export type LoadStatus = "idle" | "loading" | "loaded" | "error";

// error code stored when the server did not send a machine readable code
export const UNKNOWN_ERROR_CODE = "UNKNOWN";

export interface AuthProvidersState {
  status: LoadStatus;
  errorCode?: string;
  customProvidersAvailable: boolean;
  redirectUriBase: string | null;
  items: AdminProviderDto[];
  // keyed by provider id
  pending: Record<string, boolean>;
  // last error code per provider id (enable/disable, delete)
  errors: Record<string, string>;
  create: {pending: boolean; errorCode?: string};
  discovery: {pending: boolean; result?: DiscoveryTestResult; errorCode?: string};
}

export interface InstanceSettingsState {
  status: LoadStatus;
  errorCode?: string;
  // only contains values confirmed by the server
  settings: InstanceSettings;
  // keys with an update request in flight
  pending: Partial<Record<InstanceSettingKey, boolean>>;
  // last error code per key, cleared when a new update for that key starts
  errors: Partial<Record<InstanceSettingKey, string>>;
  providers: AuthProvidersState;
}
