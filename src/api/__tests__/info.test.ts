import {vi} from "vitest";
import {InfoAPI} from "../info";

const legacyInfo = {
  authProvider: ["GOOGLE", "OIDC"],
  anonymousLoginDisabled: false,
  allowAnonymousCustomTemplates: false,
  allowAnonymousBoardCreation: true,
  allowAnonymousHistory: false,
  serverTime: "2026-12-04T10:00:00Z",
  feedbackEnabled: false,
};

const respondWith = (body: unknown) => vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify(body), {status: 200})));

describe("InfoAPI.getServerInfo", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("maps anonymous join permission, board defaults, allowed access policies and login providers", async () => {
    respondWith({
      ...legacyInfo,
      allowAnonymousJoin: false,
      boardDefaults: {accessPolicy: "BY_INVITE", showAuthors: false, showNotesOfOtherUsers: true, showNoteReactions: false, allowStacking: true},
      allowedAccessPolicies: ["BY_INVITE", "BY_PASSPHRASE"],
      loginProviders: [
        {id: "google", type: "GOOGLE"},
        {id: "company-sso", type: "OIDC", displayName: "Company SSO"},
      ],
    });

    const info = await InfoAPI.getServerInfo();

    expect(info.allowAnonymousJoin).toBe(false);
    expect(info.boardDefaults).toEqual({accessPolicy: "BY_INVITE", showAuthors: false, showNotesOfOtherUsers: true, showNoteReactions: false, allowStacking: true});
    expect(info.allowedAccessPolicies).toEqual(["BY_INVITE", "BY_PASSPHRASE"]);
    expect(info.loginProviders).toEqual([
      {id: "google", type: "GOOGLE"},
      {id: "company-sso", type: "OIDC", displayName: "Company SSO"},
    ]);
  });

  it("keeps mapping the existing fields", async () => {
    respondWith(legacyInfo);

    const info = await InfoAPI.getServerInfo();

    expect(info).toMatchObject({
      enabledAuthProvider: ["GOOGLE", "OIDC"],
      anonymousLoginDisabled: false,
      allowAnonymousCustomTemplates: false,
      allowAnonymousBoardCreation: true,
      allowAnonymousHistory: false,
      feedbackEnabled: false,
      serverTime: new Date("2026-12-04T10:00:00Z").getTime(),
    });
  });

  describe("falls back to today's behaviour when an older server omits the new fields", () => {
    it("allows anonymous users to join boards", async () => {
      respondWith(legacyInfo);

      expect((await InfoAPI.getServerInfo()).allowAnonymousJoin).toBe(true);
    });

    it("allows all access policies", async () => {
      respondWith(legacyInfo);

      const {allowedAccessPolicies} = await InfoAPI.getServerInfo();

      expect(allowedAccessPolicies).toEqual(expect.arrayContaining(["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"]));
      expect(allowedAccessPolicies).toHaveLength(3);
    });

    it("uses public boards with all board options enabled as board defaults", async () => {
      respondWith(legacyInfo);

      expect((await InfoAPI.getServerInfo()).boardDefaults).toEqual({
        accessPolicy: "PUBLIC",
        showAuthors: true,
        showNotesOfOtherUsers: true,
        showNoteReactions: true,
        allowStacking: true,
      });
    });

    it("derives login providers from the enabled auth provider types", async () => {
      respondWith(legacyInfo);

      expect((await InfoAPI.getServerInfo()).loginProviders).toEqual([
        {id: "google", type: "GOOGLE"},
        {id: "oidc", type: "OIDC"},
      ]);
    });

    it("has no login providers when the server has no auth providers", async () => {
      respondWith({...legacyInfo, authProvider: []});

      expect((await InfoAPI.getServerInfo()).loginProviders).toEqual([]);
    });
  });

  it("does not derive login providers when the server explicitly sends an empty list", async () => {
    respondWith({...legacyInfo, loginProviders: []});

    expect((await InfoAPI.getServerInfo()).loginProviders).toEqual([]);
  });
});
