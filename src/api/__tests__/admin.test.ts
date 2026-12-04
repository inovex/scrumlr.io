import {Mock, vi} from "vitest";
import {AdminProviderDto, AdminProvidersDto, AdminSettingsDto, CreateAuthProviderRequest, InstanceTemplateRequest} from "store/features/instanceSettings/types";
import {TemplateWithColumns} from "store/features/templates/types";
import {AdminAPI} from "../admin";
import {ApiError} from "../apiError";
import {buildUrl} from "../index";

const jsonResponse = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), {status});

const settingsDto: AdminSettingsDto = {
  settings: {
    anonymousLoginEnabled: true,
    anonymousBoardCreationEnabled: true,
    anonymousJoinEnabled: false,
    anonymousCustomTemplatesEnabled: true,
    anonymousHistoryEnabled: false,
  },
};

const provider: AdminProviderDto = {
  id: "company-sso",
  type: "OIDC",
  displayName: "Company SSO",
  source: "DATABASE",
  enabled: false,
  status: "OK",
  current: false,
  discoveryUrl: "https://sso.example.com/.well-known/openid-configuration",
  clientId: "scrumlr",
  hasClientSecret: true,
};

const providersDto: AdminProvidersDto = {customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: [provider]};

const createProviderBody: CreateAuthProviderRequest = {
  id: "company-sso",
  displayName: "Company SSO",
  discoveryUrl: "https://sso.example.com/.well-known/openid-configuration",
  clientId: "scrumlr",
  clientSecret: "s3cret",
};

const templateBody: InstanceTemplateRequest = {
  template: {name: "Lean Coffee", description: "Discuss what matters"},
  columns: [{name: "To discuss", description: "", color: "backlog-blue", visible: true, index: 0}],
};

const templateWithColumns = {
  template: {id: "template-id", creator: null, name: "Lean Coffee", description: "Discuss what matters", favourite: false, createdAt: "", modifiedAt: ""},
  columns: [{id: "column-id", template: "template-id", name: "To discuss", description: "", color: "backlog-blue", visible: true, index: 0}],
} as unknown as TemplateWithColumns;

describe("AdminAPI", () => {
  let fetchMock: Mock;

  const respondWith = (response: Response) => {
    fetchMock = vi.fn().mockResolvedValue(response);
    vi.stubGlobal("fetch", fetchMock);
  };

  const sentRequest = () => {
    expect(fetchMock).toHaveBeenCalledOnce();
    const [url, init] = fetchMock.mock.calls[0] as [URL | string, RequestInit | undefined];
    return {
      url: String(url),
      method: init?.method ?? "GET",
      credentials: init?.credentials,
      body: typeof init?.body === "string" ? JSON.parse(init.body) : init?.body,
    };
  };

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  describe("sends authenticated requests to the admin endpoints and returns the response body", () => {
    it.each([
      ["getSettings", () => AdminAPI.getSettings(), "GET", "./admin/settings", undefined, 200, settingsDto, settingsDto],
      [
        "updateSettings sends a partial patch",
        () => AdminAPI.updateSettings({anonymousJoinEnabled: false}),
        "PUT",
        "./admin/settings",
        {settings: {anonymousJoinEnabled: false}},
        200,
        settingsDto,
        settingsDto,
      ],
      ["getProviders", () => AdminAPI.getProviders(), "GET", "./admin/providers", undefined, 200, providersDto, providersDto],
      ["setProviderEnabled", () => AdminAPI.setProviderEnabled("company-sso", true), "PUT", "./admin/providers/company-sso/enabled", {enabled: true}, 200, provider, provider],
      ["createProvider passes the client secret", () => AdminAPI.createProvider(createProviderBody), "POST", "./admin/providers", createProviderBody, 201, provider, provider],
      ["deleteProvider", () => AdminAPI.deleteProvider("company-sso"), "DELETE", "./admin/providers/company-sso", undefined, 204, undefined, undefined],
      [
        "testProviderDiscovery",
        () => AdminAPI.testProviderDiscovery("https://sso.example.com/.well-known/openid-configuration"),
        "POST",
        "./admin/providers/test",
        {discoveryUrl: "https://sso.example.com/.well-known/openid-configuration"},
        200,
        {ok: true, issuer: "https://sso.example.com"},
        {ok: true, issuer: "https://sso.example.com"},
      ],
      ["getInstanceTemplates", () => AdminAPI.getInstanceTemplates(), "GET", "./admin/templates", undefined, 200, [templateWithColumns], [templateWithColumns]],
      ["createInstanceTemplate", () => AdminAPI.createInstanceTemplate(templateBody), "POST", "./admin/templates", templateBody, 201, templateWithColumns, templateWithColumns],
      [
        "updateInstanceTemplate replaces the template",
        () => AdminAPI.updateInstanceTemplate("template-id", templateBody),
        "PUT",
        "./admin/templates/template-id",
        templateBody,
        200,
        templateWithColumns,
        templateWithColumns,
      ],
      ["deleteInstanceTemplate", () => AdminAPI.deleteInstanceTemplate("template-id"), "DELETE", "./admin/templates/template-id", undefined, 204, undefined, undefined],
    ] as const)("%s", async (_name, call, method, path, body, status, responseBody, expected) => {
      respondWith(jsonResponse(status, responseBody));

      await expect(call()).resolves.toEqual(expected);

      const request = sentRequest();
      expect(request.url).toBe(buildUrl(path).toString());
      expect(request.method).toBe(method);
      expect(request.credentials).toBe("include");
      expect(request.body).toEqual(body);
    });
  });

  it("returns a failed discovery test as result instead of throwing", async () => {
    respondWith(jsonResponse(200, {ok: false, error: "no issuer found"}));

    await expect(AdminAPI.testProviderDiscovery("https://invalid.example.com")).resolves.toEqual({ok: false, error: "no issuer found"});
  });

  describe("throws an ApiError with status and code on error responses", () => {
    it.each([
      ["updateSettings breaks the last login method", () => AdminAPI.updateSettings({anonymousLoginEnabled: false}), 422, "NO_LOGIN_METHOD"],
      ["updateSettings with an invalid value", () => AdminAPI.updateSettings({boardDefaultAccessPolicy: "NOPE"}), 400, "INVALID_SETTING"],
      ["setProviderEnabled disables the own provider", () => AdminAPI.setProviderEnabled("google", false), 422, "SELF_LOCKOUT"],
      ["createProvider with a taken id", () => AdminAPI.createProvider(createProviderBody), 409, "PROVIDER_ID_TAKEN"],
      ["deleteProvider of a deployment provider", () => AdminAPI.deleteProvider("google"), 409, "PROVIDER_MANAGED_BY_DEPLOYMENT"],
    ] as const)("%s", async (_name, call, status, code) => {
      respondWith(jsonResponse(status, {status: "error", error: "rejected", code}));

      const error = await call().catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status, code});
    });

    it.each([
      ["getSettings as non admin", () => AdminAPI.getSettings(), 403],
      ["deleteInstanceTemplate of an unknown template", () => AdminAPI.deleteInstanceTemplate("unknown"), 404],
      ["getProviders on a server error", () => AdminAPI.getProviders(), 500],
    ] as const)("%s without code", async (_name, call, status) => {
      respondWith(jsonResponse(status, {status: "error", error: "rejected"}));

      const error = await call().catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status, code: undefined});
    });
  });
});
