import {Mock, vi} from "vitest";
import {AuditEntryDetail, AuditLogPage} from "types/adminAudit";
import {AdminAuditAPI} from "../adminAudit";
import {ApiError} from "../apiError";
import {buildUrl} from "../index";

const jsonResponse = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), {status});

const ENTRY_ID = "6a1d2c3b-7777-4e8f-9a0b-00000000a001";
const ACTOR_ID = "7b3e1f0a-1111-4c2d-9e8f-000000000001";
const TARGET_ID = "9b1e5d2c-3333-4a4b-9c8d-0000000044aa";

const entry: AuditEntryDetail = {
  id: ENTRY_ID,
  occurredAt: "2026-12-04T14:32:00Z",
  actor: {type: "ADMIN", id: ACTOR_ID, label: "Anna K."},
  action: "admin.granted",
  target: {type: "USER", id: TARGET_ID, label: "Lena S."},
  outcome: "SUCCESS",
  reasonCode: null,
  ticketRef: null,
  details: {},
};

const page: AuditLogPage = {entries: [entry], nextCursor: "b2Zmc2V0", retentionDays: 365};

describe("AdminAuditAPI", () => {
  let fetchMock: Mock;

  const respondWith = (response: Response) => {
    fetchMock = vi.fn().mockResolvedValue(response);
    vi.stubGlobal("fetch", fetchMock);
  };

  const sentRequest = () => {
    expect(fetchMock).toHaveBeenCalledOnce();
    const [url, init] = fetchMock.mock.calls[0] as [URL | string, RequestInit | undefined];
    const parsed = new URL(String(url));
    return {
      url: parsed,
      path: `${parsed.origin}${parsed.pathname}`,
      method: init?.method ?? "GET",
      credentials: init?.credentials,
      body: init?.body,
    };
  };

  const auditLogPath = buildUrl("./admin/audit-log").toString();

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  describe("getAuditLog", () => {
    it("loads the first page without filters as authenticated GET without query and returns the page", async () => {
      respondWith(jsonResponse(200, page));

      await expect(AdminAuditAPI.getAuditLog()).resolves.toEqual(page);

      const request = sentRequest();
      expect(request.path).toBe(auditLogPath);
      expect(request.method).toBe("GET");
      expect(request.credentials).toBe("include");
      expect(request.body).toBeUndefined();
      expect([...request.url.searchParams.keys()]).toEqual([]);
    });

    it("sends every filter and the page as query parameters, several actions as one comma separated value", async () => {
      respondWith(jsonResponse(200, page));

      await AdminAuditAPI.getAuditLog({
        actions: ["user.deleted", "board.deleted"],
        actorId: ACTOR_ID,
        targetId: TARGET_ID,
        outcome: "DENIED",
        from: "2026-12-01T00:00:00.000Z",
        to: "2026-12-05T00:00:00.000Z",
        cursor: "b2Zmc2V0",
        limit: 50,
      });

      const {url} = sentRequest();
      expect(url.searchParams.getAll("action")).toEqual(["user.deleted,board.deleted"]);
      expect(url.searchParams.get("actorId")).toBe(ACTOR_ID);
      expect(url.searchParams.get("targetId")).toBe(TARGET_ID);
      expect(url.searchParams.get("outcome")).toBe("DENIED");
      expect(url.searchParams.get("from")).toBe("2026-12-01T00:00:00.000Z");
      expect(url.searchParams.get("to")).toBe("2026-12-05T00:00:00.000Z");
      expect(url.searchParams.get("cursor")).toBe("b2Zmc2V0");
      expect(url.searchParams.get("limit")).toBe("50");
    });

    it("leaves out filters that are not set, also an empty list of actions", async () => {
      respondWith(jsonResponse(200, page));

      await AdminAuditAPI.getAuditLog({actions: [], outcome: "SUCCESS"});

      const {url} = sentRequest();
      expect([...url.searchParams.keys()]).toEqual(["outcome"]);
    });

    it("returns the last page with nextCursor null", async () => {
      const lastPage: AuditLogPage = {entries: [entry], nextCursor: null, retentionDays: 90};
      respondWith(jsonResponse(200, lastPage));

      await expect(AdminAuditAPI.getAuditLog({cursor: "b2Zmc2V0"})).resolves.toEqual(lastPage);
    });
  });

  describe("getAuditEntry", () => {
    it("loads one entry with its receipt as authenticated GET", async () => {
      const deletion: AuditEntryDetail = {
        ...entry,
        action: "board.deleted",
        target: {type: "BOARD", id: TARGET_ID, label: null},
        reasonCode: "ABANDONED",
        receipt: {
          auditId: ENTRY_ID,
          boardId: TARGET_ID,
          deletedAt: "2026-12-04T14:32:00Z",
          actorLabel: "Anna K.",
          reasonCode: "ABANDONED",
          ticketRef: null,
          counts: {notes: 12, participants: 4},
          backupNotice: {key: "Admin.UsersData.backupNotice.general", days: null},
        },
      };
      respondWith(jsonResponse(200, deletion));

      await expect(AdminAuditAPI.getAuditEntry(ENTRY_ID)).resolves.toEqual(deletion);

      const request = sentRequest();
      expect(request.path).toBe(buildUrl(`./admin/audit-log/${ENTRY_ID}`).toString());
      expect(request.method).toBe("GET");
      expect(request.credentials).toBe("include");
    });

    it("encodes the entry id in the path", async () => {
      respondWith(jsonResponse(400, {status: "error", error: "invalid id", code: "INVALID_ID"}));

      await AdminAuditAPI.getAuditEntry("a/b").catch(() => undefined);

      expect(sentRequest().path).toBe(buildUrl("./admin/audit-log/a%2Fb").toString());
    });
  });

  describe("throws an ApiError with status and code on error responses", () => {
    it.each([
      ["getAuditLog with an unknown action", () => AdminAuditAPI.getAuditLog({actions: ["user.anonymized"]}), 400, "INVALID_FILTER"],
      ["getAuditLog with an invalid actor id", () => AdminAuditAPI.getAuditLog({actorId: "abc"}), 400, "INVALID_ID"],
      ["getAuditLog with an invalid cursor", () => AdminAuditAPI.getAuditLog({cursor: "???"}), 400, "INVALID_CURSOR"],
      ["getAuditLog with a limit out of range", () => AdminAuditAPI.getAuditLog({limit: 500}), 400, "INVALID_LIMIT"],
      ["getAuditEntry with an invalid id", () => AdminAuditAPI.getAuditEntry("abc"), 400, "INVALID_ID"],
      ["getAuditEntry of an entry that doesn't exist", () => AdminAuditAPI.getAuditEntry(ENTRY_ID), 404, "AUDIT_ENTRY_NOT_FOUND"],
    ] as const)("%s", async (_name, call, status, code) => {
      respondWith(jsonResponse(status, {status: "error", error: "rejected", code}));

      const error = await call().catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status, code});
    });

    it("getAuditLog for a user without administrator rights (403 without code)", async () => {
      respondWith(jsonResponse(403, {status: "error", error: "forbidden"}));

      const error = await AdminAuditAPI.getAuditLog().catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 403, code: undefined});
    });
  });
});
