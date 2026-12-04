import {
  AdminProviderDto,
  AdminProvidersDto,
  AdminSettingsDto,
  CreateAuthProviderRequest,
  DiscoveryTestResult,
  InstanceSettings,
  InstanceTemplateRequest,
} from "store/features/instanceSettings/types";
import {TemplateWithColumns} from "store/features/templates/types";

// All functions throw an `ApiError` (see ./apiError) with `status` and the server's `code` on failure.
export const AdminAPI = {
  /** GET /admin/settings */
  getSettings: async (): Promise<AdminSettingsDto> => {
    throw new Error("not implemented");
  },

  /** PUT /admin/settings with body `{settings: patch}` (partial patch) */
  updateSettings: async (_patch: InstanceSettings): Promise<AdminSettingsDto> => {
    throw new Error("not implemented");
  },

  /** GET /admin/providers */
  getProviders: async (): Promise<AdminProvidersDto> => {
    throw new Error("not implemented");
  },

  /** PUT /admin/providers/{id}/enabled with body `{enabled}` */
  setProviderEnabled: async (_id: string, _enabled: boolean): Promise<AdminProviderDto> => {
    throw new Error("not implemented");
  },

  /** POST /admin/providers */
  createProvider: async (_body: CreateAuthProviderRequest): Promise<AdminProviderDto> => {
    throw new Error("not implemented");
  },

  /** DELETE /admin/providers/{id} */
  deleteProvider: async (_id: string): Promise<void> => {
    throw new Error("not implemented");
  },

  /** POST /admin/providers/test with body `{discoveryUrl}` */
  testProviderDiscovery: async (_discoveryUrl: string): Promise<DiscoveryTestResult> => {
    throw new Error("not implemented");
  },

  /** GET /admin/templates */
  getInstanceTemplates: async (): Promise<TemplateWithColumns[]> => {
    throw new Error("not implemented");
  },

  /** POST /admin/templates */
  createInstanceTemplate: async (_body: InstanceTemplateRequest): Promise<TemplateWithColumns> => {
    throw new Error("not implemented");
  },

  /** PUT /admin/templates/{id} (replaces template and columns completely) */
  updateInstanceTemplate: async (_id: string, _body: InstanceTemplateRequest): Promise<TemplateWithColumns> => {
    throw new Error("not implemented");
  },

  /** DELETE /admin/templates/{id} */
  deleteInstanceTemplate: async (_id: string): Promise<void> => {
    throw new Error("not implemented");
  },
};
