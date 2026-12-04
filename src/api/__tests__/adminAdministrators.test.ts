import {Mock, vi} from "vitest";
import {AdminUserPreviewDto, InstanceAdminDto, InstanceAdminListDto} from "store/features/instanceSettings/types";
import {AdminAPI} from "../admin";
import {ApiError} from "../apiError";
import {buildUrl} from "../index";

const jsonResponse = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), {status});

const USER_ID = "3f2a9c1e-2222-4b3c-8d9e-000000000e81";

const admin: InstanceAdminDto = {id: USER_ID, name: "Anna K.", accountType: "GOOGLE", current: false};
const adminList: InstanceAdminListDto = {admins: [admin]};
const preview: AdminUserPreviewDto = {id: USER_ID, name: "Anna K.", accountType: "GOOGLE", instanceRole: "USER", boardCount: 14};

describe("AdminAPI administrators", () => {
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

  describe("sends authenticated requests to the admin management endpoints and returns the response body", () => {
    it.each([
      ["getInstanceAdmins", () => AdminAPI.getInstanceAdmins(), "GET", "./admin/admins", undefined, 200, adminList, adminList],
      ["getAdminUserPreview", () => AdminAPI.getAdminUserPreview(USER_ID), "GET", `./admin/users/${USER_ID}`, undefined, 200, preview, preview],
      ["addInstanceAdmin makes a user an administrator", () => AdminAPI.addInstanceAdmin(USER_ID), "POST", "./admin/admins", {userId: USER_ID}, 201, admin, admin],
      ["addInstanceAdmin accepts a user who already is an administrator", () => AdminAPI.addInstanceAdmin(USER_ID), "POST", "./admin/admins", {userId: USER_ID}, 200, admin, admin],
      ["removeInstanceAdmin", () => AdminAPI.removeInstanceAdmin(USER_ID), "DELETE", `./admin/admins/${USER_ID}`, undefined, 204, undefined, undefined],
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

  it("encodes the user id in the path", async () => {
    respondWith(jsonResponse(404, {status: "error", error: "not found", code: "USER_NOT_FOUND"}));

    await AdminAPI.getAdminUserPreview("a/b").catch(() => undefined);

    expect(sentRequest().url).toBe(buildUrl("./admin/users/a%2Fb").toString());
  });

  describe("throws an ApiError with status and code on error responses", () => {
    it.each([
      ["getAdminUserPreview of an unknown user", () => AdminAPI.getAdminUserPreview(USER_ID), 404, "USER_NOT_FOUND"],
      ["addInstanceAdmin of an anonymous user", () => AdminAPI.addInstanceAdmin(USER_ID), 422, "ANONYMOUS_USER"],
      ["addInstanceAdmin of an unknown user", () => AdminAPI.addInstanceAdmin(USER_ID), 404, "USER_NOT_FOUND"],
      ["removeInstanceAdmin of the own account", () => AdminAPI.removeInstanceAdmin(USER_ID), 422, "SELF_DEMOTION"],
      ["removeInstanceAdmin of the last administrator", () => AdminAPI.removeInstanceAdmin(USER_ID), 422, "LAST_ADMIN"],
      ["removeInstanceAdmin of a user who is no administrator", () => AdminAPI.removeInstanceAdmin(USER_ID), 404, "NOT_AN_ADMIN"],
    ] as const)("%s", async (_name, call, status, code) => {
      respondWith(jsonResponse(status, {status: "error", error: "rejected", code}));

      const error = await call().catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status, code});
    });

    it("getInstanceAdmins on a server error without code", async () => {
      respondWith(jsonResponse(500, {status: "error", error: "rejected"}));

      const error = await AdminAPI.getInstanceAdmins().catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 500, code: undefined});
    });
  });
});
