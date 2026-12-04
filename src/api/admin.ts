import {
  AdminProviderDto,
  AdminUserPreviewDto,
  InstanceAdminDto,
  InstanceAdminListDto,
  AdminProvidersDto,
  AdminSettingsDto,
  CreateAuthProviderRequest,
  DiscoveryTestResult,
  InstanceSettings,
  InstanceTemplateRequest,
} from "store/features/instanceSettings/types";
import {TemplateWithColumns} from "store/features/templates/types";
import {toApiError} from "./apiError";
import {buildUrl} from "./index";

type Method = "GET" | "POST" | "PUT" | "DELETE";

/**
 * Sends an authenticated request and returns the parsed JSON body (or nothing for 204).
 * Throws an `ApiError` with the status and the server's `code` if the status is not the expected one.
 */
const request = async <T>(method: Method, path: string, expectedStatus: number, message: string, body?: unknown): Promise<T> => {
  const response = await fetch(buildUrl(path), {
    method,
    credentials: "include",
    ...(body === undefined ? {} : {body: JSON.stringify(body)}),
  });

  if (response.status !== expectedStatus) {
    throw await toApiError(response, message);
  }
  if (response.status === 204) {
    return undefined as T;
  }
  return (await response.json()) as T;
};

// All functions throw an `ApiError` (see ./apiError) with `status` and the server's `code` on failure.
export const AdminAPI = {
  /** GET /admin/settings */
  getSettings: (): Promise<AdminSettingsDto> => request("GET", "./admin/settings", 200, "unable to load instance settings"),

  /** PUT /admin/settings with body `{settings: patch}` (partial patch) */
  updateSettings: (patch: InstanceSettings): Promise<AdminSettingsDto> => request("PUT", "./admin/settings", 200, "unable to update instance settings", {settings: patch}),

  /** GET /admin/providers */
  getProviders: (): Promise<AdminProvidersDto> => request("GET", "./admin/providers", 200, "unable to load auth providers"),

  /** PUT /admin/providers/{id}/enabled with body `{enabled}` */
  setProviderEnabled: (id: string, enabled: boolean): Promise<AdminProviderDto> =>
    request("PUT", `./admin/providers/${encodeURIComponent(id)}/enabled`, 200, "unable to change auth provider", {enabled}),

  /** POST /admin/providers */
  createProvider: (body: CreateAuthProviderRequest): Promise<AdminProviderDto> => request("POST", "./admin/providers", 201, "unable to create auth provider", body),

  /** DELETE /admin/providers/{id} */
  deleteProvider: (id: string): Promise<void> => request("DELETE", `./admin/providers/${encodeURIComponent(id)}`, 204, "unable to delete auth provider"),

  /** POST /admin/providers/test with body `{discoveryUrl}` */
  testProviderDiscovery: (discoveryUrl: string): Promise<DiscoveryTestResult> =>
    request("POST", "./admin/providers/test", 200, "unable to test auth provider discovery", {discoveryUrl}),

  /** GET /admin/templates */
  getInstanceTemplates: (): Promise<TemplateWithColumns[]> => request("GET", "./admin/templates", 200, "unable to load instance templates"),

  /** POST /admin/templates */
  createInstanceTemplate: (body: InstanceTemplateRequest): Promise<TemplateWithColumns> => request("POST", "./admin/templates", 201, "unable to create instance template", body),

  /** PUT /admin/templates/{id} (replaces template and columns completely) */
  updateInstanceTemplate: (id: string, body: InstanceTemplateRequest): Promise<TemplateWithColumns> =>
    request("PUT", `./admin/templates/${encodeURIComponent(id)}`, 200, "unable to update instance template", body),

  /** DELETE /admin/templates/{id} */
  deleteInstanceTemplate: (id: string): Promise<void> => request("DELETE", `./admin/templates/${encodeURIComponent(id)}`, 204, "unable to delete instance template"),

  /** GET /admin/admins */
  getInstanceAdmins: (): Promise<InstanceAdminListDto> => Promise.reject(new Error("not implemented")),

  /** GET /admin/users/{id} */
  getAdminUserPreview: (_userId: string): Promise<AdminUserPreviewDto> => Promise.reject(new Error("not implemented")),

  /** POST /admin/admins with body `{userId}`; resolves for a new admin (201) and for an existing admin (200) */
  addInstanceAdmin: (_userId: string): Promise<InstanceAdminDto> => Promise.reject(new Error("not implemented")),

  /** DELETE /admin/admins/{id} */
  removeInstanceAdmin: (_userId: string): Promise<void> => Promise.reject(new Error("not implemented")),
};
