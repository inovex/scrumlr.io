import {vi} from "vitest";
import {ParticipantsAPI} from "../participant";

describe("ParticipantsAPI", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it("joinBoard returns BANNED when backend returns a prefixed board error", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      status: 403,
      redirected: false,
      json: vi.fn().mockResolvedValue({
        status: "Forbidden.",
        error: "board error [FORBIDDEN]: participant is currently banned from this session",
      }),
    });
    vi.stubGlobal("fetch", fetchMock);

    await expect(ParticipantsAPI.joinBoard("board-id")).resolves.toEqual({status: "BANNED"});
  });

  it("joinBoard returns PASSPHRASE_REQUIRED for first passphrase challenge", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      status: 400,
      redirected: false,
      json: vi.fn().mockResolvedValue({
        status: "Bad request.",
        error: "missing passphrase",
      }),
    });
    vi.stubGlobal("fetch", fetchMock);

    await expect(ParticipantsAPI.joinBoard("board-id")).resolves.toEqual({status: "PASSPHRASE_REQUIRED"});
  });

  it("joinBoard returns WRONG_PASSPHRASE when passphrase is provided and rejected", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      status: 400,
      redirected: false,
      json: vi.fn().mockResolvedValue({
        status: "Bad request.",
        error: "wrong passphrase",
      }),
    });
    vi.stubGlobal("fetch", fetchMock);

    await expect(ParticipantsAPI.joinBoard("board-id", "wrong")).resolves.toEqual({status: "WRONG_PASSPHRASE"});
  });
  it("joinBoard returns ANONYMOUS_JOIN_DISABLED instead of BANNED when anonymous users may not join", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(new Response(JSON.stringify({status: "Forbidden.", error: "anonymous users may not join boards", code: "ANONYMOUS_JOIN_DISABLED"}), {status: 403}));
    vi.stubGlobal("fetch", fetchMock);

    await expect(ParticipantsAPI.joinBoard("board-id")).resolves.toEqual({status: "ANONYMOUS_JOIN_DISABLED"});
  });

  it("joinBoard still returns BANNED for a 403 with an unknown code", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({status: "Forbidden.", error: "forbidden", code: "SOMETHING_NEW"}), {status: 403}));
    vi.stubGlobal("fetch", fetchMock);

    await expect(ParticipantsAPI.joinBoard("board-id")).resolves.toEqual({status: "BANNED"});
  });

  it("joinBoard still returns BANNED for a 403 without a JSON body", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response("Forbidden", {status: 403}));
    vi.stubGlobal("fetch", fetchMock);

    await expect(ParticipantsAPI.joinBoard("board-id")).resolves.toEqual({status: "BANNED"});
  });
});
