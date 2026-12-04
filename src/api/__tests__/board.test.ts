import {vi} from "vitest";
import {SERVER_HTTP_URL} from "config";
import {BoardImportData} from "store/features/board/types";
import {BoardAPI} from "../board";
import {ApiError} from "../apiError";
import * as config from "config";

describe("BoardAPI", () => {
  const payload = {
    board: {
      name: "Imported Board",
      accessPolicy: "PUBLIC",
    },
    columns: [],
    notes: [],
    participants: [],
    votings: null,
  } as BoardImportData;

  beforeEach(() => {
    vi.spyOn(config, "SERVER_HTTP_URL", "get").mockReturnValue("http://localhost:8080");
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it("importBoard returns the full import response body", async () => {
    const responseBody = {
      id: "new-board-id",
      importWarnings: {
        removedNotesMissingAuthorCount: 2,
      },
    };
    const fetchMock = vi.fn().mockResolvedValue({
      status: 201,
      json: vi.fn().mockResolvedValue(responseBody),
    });
    vi.stubGlobal("fetch", fetchMock);

    await expect(BoardAPI.importBoard(payload)).resolves.toEqual(responseBody);

    expect(fetchMock).toHaveBeenCalledWith(new URL(`${SERVER_HTTP_URL}/import`), {
      method: "POST",
      credentials: "include",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify(payload),
    });
  });

  it("importBoard throws for non-201 responses", async () => {
    const fetchMock = vi.fn().mockResolvedValue({status: 500});
    vi.stubGlobal("fetch", fetchMock);

    await expect(BoardAPI.importBoard(payload)).rejects.toThrow("unable to import board");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  describe("errors of the server when creating or updating a board", () => {
    const rejectedResponse = (status: number, body?: unknown) => ({
      status,
      json: body === undefined ? vi.fn().mockRejectedValue(new SyntaxError("Unexpected end of JSON input")) : vi.fn().mockResolvedValue(body),
    });

    const policyNotAllowed = rejectedResponse(400, {status: "Bad Request", error: "access policy not allowed", code: "ACCESS_POLICY_NOT_ALLOWED"});

    it("createBoard rejects with an ApiError carrying the status and the code of the server", async () => {
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue(policyNotAllowed));

      const error = await BoardAPI.createBoard("Retro", undefined, {policy: "PUBLIC"}, []).catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 400, code: "ACCESS_POLICY_NOT_ALLOWED"});
      expect((error as ApiError).message).toContain("unable to create board");
    });

    it("editBoard rejects with an ApiError carrying the status and the code of the server", async () => {
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue(policyNotAllowed));

      const error = await BoardAPI.editBoard("board-id", {accessPolicy: "BY_INVITE"}).catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 400, code: "ACCESS_POLICY_NOT_ALLOWED"});
      expect((error as ApiError).message).toContain("unable to update board");
    });

    it("createBoard rejects with an ApiError without code when the server sends no JSON body", async () => {
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue(rejectedResponse(500)));

      const error = await BoardAPI.createBoard("Retro", undefined, {policy: "PUBLIC"}, []).catch((e: unknown) => e);

      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({status: 500, code: undefined});
    });

    it("editBoard keeps reporting network failures as failed board update", async () => {
      vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));

      await expect(BoardAPI.editBoard("board-id", {accessPolicy: "BY_INVITE"})).rejects.toThrow("unable to update board");
    });
  });
});
