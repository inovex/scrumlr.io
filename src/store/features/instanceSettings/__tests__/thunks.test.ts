import {Mock, vi} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import getTestStore from "utils/test/getTestStore";
import {initialInstanceSettingsState} from "../reducer";
import {
  createAuthProvider,
  deleteAuthProvider,
  fetchAuthProviders,
  fetchInstanceSettings,
  saveInstanceSettings,
  setAuthProviderEnabled,
  testAuthProviderDiscovery,
  updateInstanceSetting,
} from "../thunks";
import {AdminProviderDto, AdminSettingsDto, CreateAuthProviderRequest, InstanceSettings, InstanceSettingsState, UNKNOWN_ERROR_CODE} from "../types";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    setProviderEnabled: vi.fn(),
    createProvider: vi.fn(),
    deleteProvider: vi.fn(),
    testProviderDiscovery: vi.fn(),
  },
}));
vi.mock("utils/Toast", () => ({Toast: {error: vi.fn(), success: vi.fn(), info: vi.fn()}}));

const deferred = <T>() => {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return {promise, resolve, reject};
};

const settings: InstanceSettings = {
  anonymousLoginEnabled: true,
  anonymousBoardCreationEnabled: true,
  anonymousJoinEnabled: true,
  anonymousCustomTemplatesEnabled: true,
  anonymousHistoryEnabled: false,
};

const google: AdminProviderDto = {id: "google", type: "GOOGLE", displayName: null, source: "DEPLOYMENT", enabled: true, status: "OK", current: true};
const companySso: AdminProviderDto = {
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

const storeWith = (overwrite: Partial<InstanceSettingsState> = {}) => getTestStore({instanceSettings: {...initialInstanceSettingsState, status: "loaded", settings, ...overwrite}});

const storeWithProviders = (items: AdminProviderDto[] = [google, companySso]) =>
  getTestStore({
    instanceSettings: {
      ...initialInstanceSettingsState,
      providers: {...initialInstanceSettingsState.providers, status: "loaded", customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", items},
    },
  });

describe("instance settings", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  describe("loading settings", () => {
    it("is loading while the request is in flight and stores the server's settings afterwards", async () => {
      const request = deferred<AdminSettingsDto>();
      (API.getSettings as Mock).mockReturnValue(request.promise);
      const store = getTestStore();

      const action = store.dispatch(fetchInstanceSettings());
      expect(store.getState().instanceSettings.status).toBe("loading");

      request.resolve({settings});
      await action;

      expect(store.getState().instanceSettings.status).toBe("loaded");
      expect(store.getState().instanceSettings.settings).toEqual(settings);
    });

    it("ends in the error state with the error code when loading fails", async () => {
      (API.getSettings as Mock).mockRejectedValue(new ApiError("forbidden", 403, "FORBIDDEN"));
      const store = getTestStore();

      await store.dispatch(fetchInstanceSettings());

      expect(store.getState().instanceSettings.status).toBe("error");
      expect(store.getState().instanceSettings.errorCode).toBe("FORBIDDEN");
    });
  });

  describe("saving several settings together", () => {
    it("sends the settings in one request and applies them after the server confirmed them", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...settings, boardDefaultAccessPolicy: "BY_INVITE", allowedAccessPolicies: ["BY_INVITE"]}});
      const store = storeWith({settings: {...settings, boardDefaultAccessPolicy: "PUBLIC", allowedAccessPolicies: ["PUBLIC", "BY_INVITE"]}});

      await store.dispatch(saveInstanceSettings({boardDefaultAccessPolicy: "BY_INVITE", allowedAccessPolicies: ["BY_INVITE"]}));

      expect(API.updateSettings).toHaveBeenCalledTimes(1);
      expect(API.updateSettings).toHaveBeenCalledWith({boardDefaultAccessPolicy: "BY_INVITE", allowedAccessPolicies: ["BY_INVITE"]});
      expect(store.getState().instanceSettings.settings.boardDefaultAccessPolicy).toBe("BY_INVITE");
      expect(store.getState().instanceSettings.settings.allowedAccessPolicies).toEqual(["BY_INVITE"]);
    });

    it("takes over only the saved settings, so a setting changed in parallel is not overwritten by an outdated value", async () => {
      const flagRequest = deferred<AdminSettingsDto>();
      const saveRequest = deferred<AdminSettingsDto>();
      (API.updateSettings as Mock).mockReturnValueOnce(flagRequest.promise).mockReturnValueOnce(saveRequest.promise);
      const store = storeWith({settings: {...settings, boardDefaultShowAuthors: true, boardDefaultAccessPolicy: "PUBLIC"}});

      const flagUpdate = store.dispatch(updateInstanceSetting({key: "boardDefaultShowAuthors", value: false}));
      const save = store.dispatch(saveInstanceSettings({boardDefaultAccessPolicy: "BY_INVITE", allowedAccessPolicies: ["PUBLIC", "BY_INVITE"]}));
      flagRequest.resolve({settings: {...settings, boardDefaultShowAuthors: false, boardDefaultAccessPolicy: "PUBLIC"}});
      await flagUpdate;
      // answered later, but with the value of the flag from before its update
      saveRequest.resolve({settings: {...settings, boardDefaultShowAuthors: true, boardDefaultAccessPolicy: "BY_INVITE", allowedAccessPolicies: ["PUBLIC", "BY_INVITE"]}});
      await save;

      const state = store.getState().instanceSettings.settings;
      expect(state.boardDefaultShowAuthors).toBe(false);
      expect(state.boardDefaultAccessPolicy).toBe("BY_INVITE");
    });
  });

  describe("updating a setting (pessimistic)", () => {
    it("sends only the changed key to the server", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...settings, anonymousJoinEnabled: false}});
      const store = storeWith();

      await store.dispatch(updateInstanceSetting({key: "anonymousJoinEnabled", value: false}));

      expect(API.updateSettings).toHaveBeenCalledWith({anonymousJoinEnabled: false});
    });

    it("keeps the old value while the request is pending and marks only that key as pending", async () => {
      const request = deferred<AdminSettingsDto>();
      (API.updateSettings as Mock).mockReturnValue(request.promise);
      const store = storeWith();

      const action = store.dispatch(updateInstanceSetting({key: "anonymousJoinEnabled", value: false}));

      const pendingState = store.getState().instanceSettings;
      expect(pendingState.settings.anonymousJoinEnabled).toBe(true);
      expect(pendingState.pending.anonymousJoinEnabled).toBe(true);
      expect(pendingState.pending.anonymousLoginEnabled).toBeFalsy();

      request.resolve({settings: {...settings, anonymousJoinEnabled: false}});
      await action;
    });

    it("applies the value only after the server confirmed it and clears pending", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...settings, anonymousJoinEnabled: false}});
      const store = storeWith();

      await store.dispatch(updateInstanceSetting({key: "anonymousJoinEnabled", value: false}));

      const state = store.getState().instanceSettings;
      expect(state.settings.anonymousJoinEnabled).toBe(false);
      expect(state.pending.anonymousJoinEnabled).toBeFalsy();
      expect(state.errors.anonymousJoinEnabled).toBeUndefined();
    });

    it("keeps the old value and stores the error code when the server rejects the update", async () => {
      (API.updateSettings as Mock).mockRejectedValue(new ApiError("rejected", 422, "NO_LOGIN_METHOD"));
      const store = storeWith();

      await store.dispatch(updateInstanceSetting({key: "anonymousLoginEnabled", value: false}));

      const state = store.getState().instanceSettings;
      expect(state.settings.anonymousLoginEnabled).toBe(true);
      expect(state.pending.anonymousLoginEnabled).toBeFalsy();
      expect(state.errors.anonymousLoginEnabled).toBe("NO_LOGIN_METHOD");
    });

    it("stores an unknown error code when the request fails without a code", async () => {
      (API.updateSettings as Mock).mockRejectedValue(new Error("network down"));
      const store = storeWith();

      await store.dispatch(updateInstanceSetting({key: "anonymousHistoryEnabled", value: true}));

      expect(store.getState().instanceSettings.errors.anonymousHistoryEnabled).toBe(UNKNOWN_ERROR_CODE);
      expect(store.getState().instanceSettings.settings.anonymousHistoryEnabled).toBe(false);
    });

    it("clears the previous error of a key when it is updated again", async () => {
      const request = deferred<AdminSettingsDto>();
      (API.updateSettings as Mock).mockReturnValue(request.promise);
      const store = storeWith({errors: {anonymousLoginEnabled: "NO_LOGIN_METHOD", anonymousJoinEnabled: "INVALID_SETTING"}});

      const action = store.dispatch(updateInstanceSetting({key: "anonymousLoginEnabled", value: false}));

      expect(store.getState().instanceSettings.errors.anonymousLoginEnabled).toBeUndefined();
      expect(store.getState().instanceSettings.errors.anonymousJoinEnabled).toBe("INVALID_SETTING");

      request.resolve({settings: {...settings, anonymousLoginEnabled: false}});
      await action;
    });

    it("does not let parallel updates of different keys overwrite each other", async () => {
      const joinRequest = deferred<AdminSettingsDto>();
      const historyRequest = deferred<AdminSettingsDto>();
      (API.updateSettings as Mock).mockImplementation((patch: InstanceSettings) => ("anonymousJoinEnabled" in patch ? joinRequest.promise : historyRequest.promise));
      const store = storeWith();

      const joinUpdate = store.dispatch(updateInstanceSetting({key: "anonymousJoinEnabled", value: false}));
      const historyUpdate = store.dispatch(updateInstanceSetting({key: "anonymousHistoryEnabled", value: true}));
      expect(store.getState().instanceSettings.pending).toMatchObject({anonymousJoinEnabled: true, anonymousHistoryEnabled: true});

      // the history update completes first ...
      historyRequest.resolve({settings: {...settings, anonymousHistoryEnabled: true}});
      await historyUpdate;
      expect(store.getState().instanceSettings.pending.anonymousJoinEnabled).toBe(true);
      expect(store.getState().instanceSettings.settings.anonymousJoinEnabled).toBe(true);

      // ... the join response was computed before it and still contains the old history value
      joinRequest.resolve({settings: {...settings, anonymousJoinEnabled: false, anonymousHistoryEnabled: false}});
      await joinUpdate;

      const state = store.getState().instanceSettings;
      expect(state.settings.anonymousJoinEnabled).toBe(false);
      expect(state.settings.anonymousHistoryEnabled).toBe(true);
      expect(state.pending.anonymousJoinEnabled).toBeFalsy();
      expect(state.pending.anonymousHistoryEnabled).toBeFalsy();
    });

    it("keeps a successful update when an update of another key fails at the same time", async () => {
      (API.updateSettings as Mock).mockImplementation((patch: InstanceSettings) =>
        "anonymousLoginEnabled" in patch ? Promise.reject(new ApiError("rejected", 422, "NO_LOGIN_METHOD")) : Promise.resolve({settings: {...settings, ...patch}})
      );
      const store = storeWith();

      await Promise.all([
        store.dispatch(updateInstanceSetting({key: "anonymousLoginEnabled", value: false})),
        store.dispatch(updateInstanceSetting({key: "anonymousBoardCreationEnabled", value: false})),
      ]);

      const state = store.getState().instanceSettings;
      expect(state.settings.anonymousLoginEnabled).toBe(true);
      expect(state.errors.anonymousLoginEnabled).toBe("NO_LOGIN_METHOD");
      expect(state.settings.anonymousBoardCreationEnabled).toBe(false);
      expect(state.errors.anonymousBoardCreationEnabled).toBeUndefined();
    });
  });

  describe("auth providers", () => {
    it("loads providers, availability of custom providers and the redirect uri base", async () => {
      const request = deferred<unknown>();
      (API.getProviders as Mock).mockReturnValue(request.promise);
      const store = getTestStore();

      const action = store.dispatch(fetchAuthProviders());
      expect(store.getState().instanceSettings.providers.status).toBe("loading");

      request.resolve({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: [google, companySso]});
      await action;

      const providers = store.getState().instanceSettings.providers;
      expect(providers.status).toBe("loaded");
      expect(providers.items).toEqual([google, companySso]);
      expect(providers.customProvidersAvailable).toBe(true);
      expect(providers.redirectUriBase).toBe("https://scrumlr.example.com/api/login/");
    });

    it("ends in the error state when loading providers fails", async () => {
      (API.getProviders as Mock).mockRejectedValue(new ApiError("failed", 500));
      const store = getTestStore();

      await store.dispatch(fetchAuthProviders());

      expect(store.getState().instanceSettings.providers.status).toBe("error");
      expect(store.getState().instanceSettings.providers.errorCode).toBe(UNKNOWN_ERROR_CODE);
    });

    it("enables a provider only after the server confirmed it", async () => {
      const request = deferred<AdminProviderDto>();
      (API.setProviderEnabled as Mock).mockReturnValue(request.promise);
      const store = storeWithProviders();

      const action = store.dispatch(setAuthProviderEnabled({id: "company-sso", enabled: true}));

      expect(API.setProviderEnabled).toHaveBeenCalledWith("company-sso", true);
      expect(store.getState().instanceSettings.providers.pending["company-sso"]).toBe(true);
      expect(store.getState().instanceSettings.providers.items.find((p) => p.id === "company-sso")?.enabled).toBe(false);

      request.resolve({...companySso, enabled: true, status: "ERROR", statusMessage: "discovery failed"});
      await action;

      const providers = store.getState().instanceSettings.providers;
      expect(providers.items.find((p) => p.id === "company-sso")).toEqual({...companySso, enabled: true, status: "ERROR", statusMessage: "discovery failed"});
      expect(providers.items.find((p) => p.id === "google")).toEqual(google);
      expect(providers.pending["company-sso"]).toBeFalsy();
    });

    it("keeps the provider enabled and stores the error code when disabling would lock the admin out", async () => {
      (API.setProviderEnabled as Mock).mockRejectedValue(new ApiError("rejected", 422, "SELF_LOCKOUT"));
      const store = storeWithProviders();

      await store.dispatch(setAuthProviderEnabled({id: "google", enabled: false}));

      const providers = store.getState().instanceSettings.providers;
      expect(providers.items.find((p) => p.id === "google")?.enabled).toBe(true);
      expect(providers.errors.google).toBe("SELF_LOCKOUT");
      expect(providers.pending.google).toBeFalsy();
    });

    it("adds a created provider to the list", async () => {
      const body: CreateAuthProviderRequest = {
        id: "other-sso",
        displayName: "Other SSO",
        discoveryUrl: "https://other.example.com/.well-known/openid-configuration",
        clientId: "scrumlr",
        clientSecret: "s3cret",
      };
      const created: AdminProviderDto = {...companySso, id: "other-sso", displayName: "Other SSO", discoveryUrl: body.discoveryUrl};
      const request = deferred<AdminProviderDto>();
      (API.createProvider as Mock).mockReturnValue(request.promise);
      const store = storeWithProviders();

      const action = store.dispatch(createAuthProvider(body));
      expect(API.createProvider).toHaveBeenCalledWith(body);
      expect(store.getState().instanceSettings.providers.create.pending).toBe(true);

      request.resolve(created);
      await action;

      const providers = store.getState().instanceSettings.providers;
      expect(providers.items).toEqual([google, companySso, created]);
      expect(providers.create.pending).toBe(false);
      expect(providers.create.errorCode).toBeUndefined();
    });

    it("stores the error code and keeps the list when creating a provider fails", async () => {
      (API.createProvider as Mock).mockRejectedValue(new ApiError("taken", 409, "PROVIDER_ID_TAKEN"));
      const store = storeWithProviders();

      await store.dispatch(createAuthProvider({id: "google", displayName: "x", discoveryUrl: "https://x", clientId: "x", clientSecret: "x"}));

      const providers = store.getState().instanceSettings.providers;
      expect(providers.items).toEqual([google, companySso]);
      expect(providers.create.pending).toBe(false);
      expect(providers.create.errorCode).toBe("PROVIDER_ID_TAKEN");
    });

    it("removes a deleted provider from the list after the server confirmed it", async () => {
      const request = deferred<void>();
      (API.deleteProvider as Mock).mockReturnValue(request.promise);
      const store = storeWithProviders();

      const action = store.dispatch(deleteAuthProvider("company-sso"));
      expect(API.deleteProvider).toHaveBeenCalledWith("company-sso");
      expect(store.getState().instanceSettings.providers.items).toHaveLength(2);
      expect(store.getState().instanceSettings.providers.pending["company-sso"]).toBe(true);

      request.resolve();
      await action;

      expect(store.getState().instanceSettings.providers.items).toEqual([google]);
      expect(store.getState().instanceSettings.providers.pending["company-sso"]).toBeFalsy();
    });

    it("keeps a provider and stores the error code when deleting it is rejected", async () => {
      (API.deleteProvider as Mock).mockRejectedValue(new ApiError("managed", 409, "PROVIDER_MANAGED_BY_DEPLOYMENT"));
      const store = storeWithProviders();

      await store.dispatch(deleteAuthProvider("google"));

      const providers = store.getState().instanceSettings.providers;
      expect(providers.items).toEqual([google, companySso]);
      expect(providers.errors.google).toBe("PROVIDER_MANAGED_BY_DEPLOYMENT");
      expect(providers.pending.google).toBeFalsy();
    });

    describe("discovery test", () => {
      const discoveryUrl = "https://sso.example.com/.well-known/openid-configuration";

      it("is pending without a stale result and stores a successful result", async () => {
        const request = deferred<unknown>();
        (API.testProviderDiscovery as Mock).mockReturnValue(request.promise);
        const store = getTestStore({
          instanceSettings: {
            ...initialInstanceSettingsState,
            providers: {...initialInstanceSettingsState.providers, discovery: {pending: false, result: {ok: false, error: "old result"}}},
          },
        });

        const action = store.dispatch(testAuthProviderDiscovery(discoveryUrl));
        expect(API.testProviderDiscovery).toHaveBeenCalledWith(discoveryUrl);
        expect(store.getState().instanceSettings.providers.discovery.pending).toBe(true);
        expect(store.getState().instanceSettings.providers.discovery.result).toBeUndefined();

        request.resolve({ok: true, issuer: "https://sso.example.com"});
        await action;

        expect(store.getState().instanceSettings.providers.discovery).toMatchObject({pending: false, result: {ok: true, issuer: "https://sso.example.com"}});
      });

      it("stores a failed discovery as result, not as request error", async () => {
        (API.testProviderDiscovery as Mock).mockResolvedValue({ok: false, error: "no issuer found"});
        const store = getTestStore();

        await store.dispatch(testAuthProviderDiscovery(discoveryUrl));

        const {discovery} = store.getState().instanceSettings.providers;
        expect(discovery.result).toEqual({ok: false, error: "no issuer found"});
        expect(discovery.errorCode).toBeUndefined();
      });

      it("stores the error code when the test request itself fails", async () => {
        (API.testProviderDiscovery as Mock).mockRejectedValue(new ApiError("unavailable", 409, "CUSTOM_PROVIDERS_UNAVAILABLE"));
        const store = getTestStore();

        await store.dispatch(testAuthProviderDiscovery(discoveryUrl));

        const {discovery} = store.getState().instanceSettings.providers;
        expect(discovery.pending).toBe(false);
        expect(discovery.result).toBeUndefined();
        expect(discovery.errorCode).toBe("CUSTOM_PROVIDERS_UNAVAILABLE");
      });
    });
  });
});
