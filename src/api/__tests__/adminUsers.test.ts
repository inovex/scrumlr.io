import {Mock, vi} from "vitest";
import {AdminUserDetail, DeletionPlan, DeletionReceipt, UserBoardsPage, UserSearchResult} from "types/adminUsers";
import {AdminUsersAPI} from "../adminUsers";
import {ApiError} from "../apiError";
import {buildUrl} from "../index";

const jsonResponse = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), {status});

const USER_ID = "9b1e5d2c-3333-4a4b-9c8d-0000000044aa";
const BOARD_ID = "2e3f4a5b-8888-4c6d-9e0f-0000000077bb";
const LENA_ID = "5c4d3e2f-4444-4d5e-8f90-0000000000b3";

const searchResult: UserSearchResult = {
  users: [
    {
      id: USER_ID,
      name: "Max M.",
      accountType: "OIDC",
      providerName: "company-sso",
      createdAt: "2025-03-12T09:00:00Z",
      boardCount: 9,
      instanceRole: "USER",
      matchedBy: "name",
    },
  ],
  boardMatch: null,
  truncated: false,
};

const detail: AdminUserDetail = {
  id: USER_ID,
  name: "Max M.",
  accountType: "OIDC",
  instanceRole: "USER",
  boardCount: 9,
  createdAt: "2025-03-12T09:00:00Z",
  current: false,
  identities: [{providerType: "OIDC", providerName: "company-sso", subjectHint: "…a1f3"}],
  counts: {notes: 212, votes: 340, reactions: 57, templates: 2, soleOwnerBoards: 2},
};

const boardsPage: UserBoardsPage = {
  boards: [{id: BOARD_ID, name: "Team Retro Q3", role: "OWNER", joinedAt: "2026-01-02T10:00:00Z", soleOwner: true, participantCount: 12}],
  nextCursor: "b2Zmc2V0",
};

const plan: DeletionPlan = {
  planVersion: "v1",
  counts: {notes: 212, votes: 340, reactions: 57, templates: 2, boards: 9, foreignVotesOnNotes: 41, foreignReactionsOnNotes: 9},
  soleOwnerBoards: [{id: BOARD_ID, name: "Team Retro Q3", participantCount: 12, candidates: [{id: LENA_ID, name: "Lena", role: "MODERATOR", accountType: "GOOGLE"}]}],
  backupNotice: {key: "Admin.UsersData.backupNotice.withDays", days: 30},
};

const receipt: DeletionReceipt = {
  auditId: "6a1d2c3b-7777-4e8f-9a0b-0000000000ff",
  userId: USER_ID,
  accountType: "OIDC",
  providerName: "company-sso",
  deletedAt: "2026-12-04T14:32:00Z",
  actorLabel: "Anna K.",
  reasonCode: "DATA_SUBJECT_REQUEST",
  ticketRef: "DSR-118",
  counts: {notes: 212, votes: 340, reactions: 57, templates: 2, foreignVotesOnNotes: 41, foreignReactionsOnNotes: 9},
  boardsDeleted: [],
  boardsTransferred: [{id: BOARD_ID, newOwner: LENA_ID}],
  boardsLeft: 8,
  backupNotice: {key: "Admin.UsersData.backupNotice.withDays", days: 30},
};

describe("AdminUsersAPI", () => {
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
      body: typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : init?.body,
    };
  };

  const usersPath = buildUrl("./admin/users").toString();
  const userPath = (id: string) => buildUrl(`./admin/users/${id}`).toString();

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  describe("searchUsers", () => {
    it("searches with the term as authenticated GET and returns the hits", async () => {
      respondWith(jsonResponse(200, searchResult));

      await expect(AdminUsersAPI.searchUsers("Max")).resolves.toEqual(searchResult);

      const request = sentRequest();
      expect(request.path).toBe(usersPath);
      expect(request.method).toBe("GET");
      expect(request.credentials).toBe("include");
      expect(request.body).toBeUndefined();
      expect(request.url.searchParams.get("query")).toBe("Max");
      expect(request.url.searchParams.has("accountType")).toBe(false);
    });

    it("sends terms with special characters, e.g. a board link or a provider subject, unchanged as query parameter", async () => {
      respondWith(jsonResponse(200, searchResult));

      await AdminUsersAPI.searchUsers(`https://scrumlr.example.com/board/${BOARD_ID}?x=1&y=2`);

      expect(sentRequest().url.searchParams.get("query")).toBe(`https://scrumlr.example.com/board/${BOARD_ID}?x=1&y=2`);
    });

    it("filters by account type when given", async () => {
      respondWith(jsonResponse(200, searchResult));

      await AdminUsersAPI.searchUsers("sub:1234", "OIDC");

      const {url} = sentRequest();
      expect(url.searchParams.get("query")).toBe("sub:1234");
      expect(url.searchParams.get("accountType")).toBe("OIDC");
    });

    it("returns the board a searched id belongs to and whether hits were left out", async () => {
      const boardResult: UserSearchResult = {users: [], boardMatch: {id: BOARD_ID, name: null}, truncated: true};
      respondWith(jsonResponse(200, boardResult));

      await expect(AdminUsersAPI.searchUsers(BOARD_ID)).resolves.toEqual(boardResult);
    });
  });

  describe("getUser", () => {
    it("loads the user with identities and counts as authenticated GET", async () => {
      respondWith(jsonResponse(200, detail));

      await expect(AdminUsersAPI.getUser(USER_ID)).resolves.toEqual(detail);

      const request = sentRequest();
      expect(request.path).toBe(userPath(USER_ID));
      expect(request.method).toBe("GET");
      expect(request.credentials).toBe("include");
    });

    it("encodes the id in the path", async () => {
      respondWith(jsonResponse(400, {status: "error", error: "invalid id", code: "INVALID_ID"}));

      await AdminUsersAPI.getUser("a/b").catch(() => undefined);

      expect(sentRequest().path).toBe(buildUrl("./admin/users/a%2Fb").toString());
    });
  });

  describe("getUserBoards", () => {
    it("loads the first page of boards without query", async () => {
      respondWith(jsonResponse(200, boardsPage));

      await expect(AdminUsersAPI.getUserBoards(USER_ID)).resolves.toEqual(boardsPage);

      const request = sentRequest();
      expect(request.path).toBe(buildUrl(`./admin/users/${USER_ID}/boards`).toString());
      expect(request.method).toBe("GET");
      expect(request.credentials).toBe("include");
      expect([...request.url.searchParams.keys()]).toEqual([]);
    });

    it("sends cursor and limit of the page", async () => {
      respondWith(jsonResponse(200, {...boardsPage, nextCursor: null}));

      await AdminUsersAPI.getUserBoards(USER_ID, {cursor: "b2Zmc2V0", limit: 20});

      const {url} = sentRequest();
      expect(url.searchParams.get("cursor")).toBe("b2Zmc2V0");
      expect(url.searchParams.get("limit")).toBe("20");
    });
  });

  describe("exportUser", () => {
    const exportBody = JSON.stringify({schemaVersion: 1, user: {id: USER_ID}});
    const exportResponse = (headers: Record<string, string>) => new Response(exportBody, {status: 200, headers: {"Content-Type": "application/json", ...headers}});

    it("downloads the export as file with the name given by the server", async () => {
      respondWith(exportResponse({"Content-Disposition": `attachment; filename="scrumlr-user-${USER_ID}-20261204.json"`}));

      const result = await AdminUsersAPI.exportUser(USER_ID);

      expect(result.fileName).toBe(`scrumlr-user-${USER_ID}-20261204.json`);
      expect(result.blob).toBeInstanceOf(Blob);
      expect(await result.blob.text()).toBe(exportBody);
      const request = sentRequest();
      expect(request.path).toBe(buildUrl(`./admin/users/${USER_ID}/export`).toString());
      expect(request.method).toBe("GET");
      expect(request.credentials).toBe("include");
      expect([...request.url.searchParams.keys()]).toEqual([]);
    });

    it("sends the ticket reference without surrounding spaces when given", async () => {
      respondWith(exportResponse({"Content-Disposition": 'attachment; filename="export.json"'}));

      await AdminUsersAPI.exportUser(USER_ID, "  DSR-118 ");

      expect(sentRequest().url.searchParams.get("ticketRef")).toBe("DSR-118");
    });

    it("leaves out an empty ticket reference", async () => {
      respondWith(exportResponse({"Content-Disposition": 'attachment; filename="export.json"'}));

      await AdminUsersAPI.exportUser(USER_ID, "   ");

      expect(sentRequest().url.searchParams.has("ticketRef")).toBe(false);
    });

    it("falls back to a file name with the user id when the server sends none", async () => {
      respondWith(exportResponse({}));

      const result = await AdminUsersAPI.exportUser(USER_ID);

      expect(result.fileName).toContain(USER_ID);
      expect(result.fileName).toMatch(/\.json$/);
    });
  });

  describe("getDeletionPreview", () => {
    it("asks for the deletion plan as authenticated POST with mode DELETE", async () => {
      respondWith(jsonResponse(200, plan));

      await expect(AdminUsersAPI.getDeletionPreview(USER_ID)).resolves.toEqual(plan);

      const request = sentRequest();
      expect(request.path).toBe(buildUrl(`./admin/users/${USER_ID}/deletion-preview`).toString());
      expect(request.method).toBe("POST");
      expect(request.credentials).toBe("include");
      expect(request.body).toEqual({mode: "DELETE"});
    });
  });

  describe("deleteUser", () => {
    it("deletes with mode DELETE, the plan version, every board decision, reason and reference and returns the receipt", async () => {
      respondWith(jsonResponse(200, receipt));

      await expect(
        AdminUsersAPI.deleteUser(USER_ID, {
          planVersion: "v1",
          boards: [
            {id: BOARD_ID, action: "TRANSFER", newOwner: LENA_ID},
            {id: "0d9c8b7a-5555-4e6f-a0b1-00000000c0de", action: "DELETE_BOARD"},
          ],
          reasonCode: "DATA_SUBJECT_REQUEST",
          ticketRef: "DSR-118",
        })
      ).resolves.toEqual(receipt);

      const request = sentRequest();
      expect(request.path).toBe(userPath(USER_ID));
      expect(request.method).toBe("DELETE");
      expect(request.credentials).toBe("include");
      expect(request.body).toEqual({
        mode: "DELETE",
        planVersion: "v1",
        boards: [
          {id: BOARD_ID, action: "TRANSFER", newOwner: LENA_ID},
          {id: "0d9c8b7a-5555-4e6f-a0b1-00000000c0de", action: "DELETE_BOARD"},
        ],
        reasonCode: "DATA_SUBJECT_REQUEST",
        ticketRef: "DSR-118",
      });
    });

    it("leaves out a missing ticket reference and sends an empty list without boards to decide", async () => {
      respondWith(jsonResponse(200, {...receipt, ticketRef: null}));

      await AdminUsersAPI.deleteUser(USER_ID, {planVersion: "v1", boards: [], reasonCode: "ABUSE"});

      const {body} = sentRequest();
      expect(body).toEqual({mode: "DELETE", planVersion: "v1", boards: [], reasonCode: "ABUSE"});
    });

    it("hands out the current plan of an outdated deletion with the error", async () => {
      const currentPlan: DeletionPlan = {...plan, planVersion: "v2"};
      respondWith(jsonResponse(409, {status: "Conflict", error: "plan outdated", code: "DELETION_PLAN_OUTDATED", currentPlan}));

      const error = await AdminUsersAPI.deleteUser(USER_ID, {planVersion: "v1", boards: [], reasonCode: "OTHER"}).catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 409, code: "DELETION_PLAN_OUTDATED", currentPlan});
    });

    it("hands out the receipt of an earlier deletion with the error", async () => {
      respondWith(jsonResponse(410, {status: "Gone", error: "already deleted", code: "USER_ALREADY_DELETED", receipt}));

      const error = await AdminUsersAPI.deleteUser(USER_ID, {planVersion: "v1", boards: [], reasonCode: "OTHER"}).catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 410, code: "USER_ALREADY_DELETED", receipt});
    });
  });

  describe("throws an ApiError with status and code on error responses", () => {
    it.each([
      ["searchUsers with a name that is too short", () => AdminUsersAPI.searchUsers("Ma"), 400, "QUERY_TOO_SHORT"],
      ["searchUsers with an empty provider subject", () => AdminUsersAPI.searchUsers("sub:"), 400, "QUERY_TOO_SHORT"],
      ["searchUsers with control characters", () => AdminUsersAPI.searchUsers("Max\u0007"), 400, "INVALID_QUERY"],
      ["searchUsers with an unknown account type", () => AdminUsersAPI.searchUsers("Max", "FAX"), 400, "INVALID_FILTER"],
      ["getUser with an invalid id", () => AdminUsersAPI.getUser("abc"), 400, "INVALID_ID"],
      ["getUser of a user that doesn't exist", () => AdminUsersAPI.getUser(USER_ID), 404, "USER_NOT_FOUND"],
      ["getUserBoards with an invalid cursor", () => AdminUsersAPI.getUserBoards(USER_ID, {cursor: "???"}), 400, "INVALID_CURSOR"],
      ["getUserBoards with a limit out of range", () => AdminUsersAPI.getUserBoards(USER_ID, {limit: 500}), 400, "INVALID_LIMIT"],
      ["exportUser of a user that doesn't exist", () => AdminUsersAPI.exportUser(USER_ID), 404, "USER_NOT_FOUND"],
      ["exportUser with an invalid reference", () => AdminUsersAPI.exportUser(USER_ID, "x".repeat(65)), 400, "INVALID_TICKET_REF"],
      ["getDeletionPreview of the own account", () => AdminUsersAPI.getDeletionPreview(USER_ID), 422, "SELF_DELETION"],
      ["getDeletionPreview of an administrator", () => AdminUsersAPI.getDeletionPreview(USER_ID), 422, "USER_IS_ADMIN"],
      ["getDeletionPreview of a user that was deleted", () => AdminUsersAPI.getDeletionPreview(USER_ID), 410, "USER_ALREADY_DELETED"],
      ["deleteUser with a missing board decision", () => AdminUsersAPI.deleteUser(USER_ID, {planVersion: "v1", boards: [], reasonCode: "OTHER"}), 422, "BOARD_DECISION_MISSING"],
      [
        "deleteUser with a new owner who isn't a candidate",
        () => AdminUsersAPI.deleteUser(USER_ID, {planVersion: "v1", boards: [{id: BOARD_ID, action: "TRANSFER", newOwner: USER_ID}], reasonCode: "OTHER"}),
        422,
        "INVALID_NEW_OWNER",
      ],
    ] as const)("%s", async (_name, call, status, code) => {
      respondWith(jsonResponse(status, {status: "error", error: "rejected", code}));

      const error = await call().catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status, code});
    });

    it("searchUsers for a user without administrator rights (403 without code)", async () => {
      respondWith(jsonResponse(403, {status: "error", error: "forbidden"}));

      const error = await AdminUsersAPI.searchUsers("Max").catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 403, code: undefined});
    });

    it("exportUser fails with the status when the audit entry can't be written (500 without body)", async () => {
      respondWith(new Response(null, {status: 500}));

      const error = await AdminUsersAPI.exportUser(USER_ID).catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 500, code: undefined});
    });
  });
});
