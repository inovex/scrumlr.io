import {Mock} from "vitest";
import {API} from "api";
import getTestStore from "utils/test/getTestStore";
import {Toast} from "utils/Toast";
import {initAuth, signOut} from "../thunks";
import {isInstanceAdmin} from "../selectors";

vi.mock("api", () => ({API: {signOut: vi.fn(), getCurrentUser: vi.fn(), getServerInfo: vi.fn()}}));
vi.mock("utils/Toast", () => ({
  Toast: {
    error: vi.fn(),
  },
}));

describe("auth thunks", () => {
  afterEach(() => {
    vi.clearAllMocks();
    vi.restoreAllMocks();
  });

  it("waits for the server before redirecting after logout", async () => {
    let resolveSignOut!: () => void;
    const signOutRequest = new Promise<void>((resolve) => {
      resolveSignOut = resolve;
    });
    (API.signOut as Mock).mockReturnValue(signOutRequest);
    const replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);
    const user = {id: "user-id", name: "User", isAnonymous: true};
    const store = getTestStore({auth: {initializationSucceeded: true, user}});

    const action = store.dispatch(signOut());
    await vi.waitFor(() => expect(API.signOut).toHaveBeenCalledOnce());

    expect(replace).not.toHaveBeenCalled();
    expect(store.getState().auth.user).toEqual(user);

    resolveSignOut();
    const result = await action;

    expect(signOut.fulfilled.match(result)).toBe(true);
    expect(replace).toHaveBeenCalledWith("/login");
    expect(store.getState().auth.user).toEqual(user);
  });

  it("keeps the user and offers a retry when logout fails", async () => {
    const error = new Error("Sign out failed");
    (API.signOut as Mock).mockRejectedValue(error);
    const replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);
    const user = {id: "user-id", name: "User", isAnonymous: true};
    const store = getTestStore({auth: {initializationSucceeded: true, user}});

    const result = await store.dispatch(signOut());

    expect(API.signOut).toHaveBeenCalledOnce();
    expect(signOut.rejected.match(result)).toBe(true);
    expect(replace).not.toHaveBeenCalled();
    expect(store.getState().auth.user).toEqual(user);
    expect(Toast.error).toHaveBeenCalledWith(
      expect.objectContaining({
        title: expect.any(String),
        buttons: expect.arrayContaining([expect.any(String)]),
        firstButtonOnClick: expect.any(Function),
      })
    );
  });

  // The toast retry dispatches a new signOut thunk, which must perform the
  // post-logout redirect independently of the original rejected dispatch.
  it("redirects after a successful logout retry", async () => {
    const error = new Error("Sign out failed");
    (API.signOut as Mock).mockRejectedValueOnce(error).mockResolvedValueOnce(undefined);
    const replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);
    const user = {id: "user-id", name: "User", isAnonymous: true};
    const store = getTestStore({auth: {initializationSucceeded: true, user}});

    const result = await store.dispatch(signOut());

    expect(signOut.rejected.match(result)).toBe(true);
    expect(replace).not.toHaveBeenCalled();

    const toastOptions = vi.mocked(Toast.error).mock.calls[0][0];
    toastOptions.firstButtonOnClick?.();

    await vi.waitFor(() => {
      expect(API.signOut).toHaveBeenCalledTimes(2);
      expect(replace).toHaveBeenCalledWith("/login");
    });
    expect(store.getState().auth.user).toEqual(user);
  });
  describe("initAuth", () => {
    const signInWith = async (dto: Record<string, unknown>) => {
      (API.getCurrentUser as Mock).mockResolvedValue(dto);
      (API.getServerInfo as Mock).mockReturnValue(new Promise(() => {}));
      const store = getTestStore({auth: {initializationSucceeded: null, user: undefined}});

      store.dispatch(initAuth());
      await vi.waitFor(() => expect(store.getState().auth.initializationSucceeded).toBe(true));

      return store.getState();
    };

    it("maps the instance role ADMIN of a signed in user and marks the user as instance admin", async () => {
      const state = await signInWith({id: "user-id", name: "Admin", accountType: "OIDC", instanceRole: "ADMIN"});

      expect(state.auth.user).toMatchObject({id: "user-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"});
      expect(isInstanceAdmin(state)).toBe(true);
    });

    it("maps the instance role USER and does not mark the user as instance admin", async () => {
      const state = await signInWith({id: "user-id", name: "User", accountType: "GOOGLE", instanceRole: "USER"});

      expect(state.auth.user?.instanceRole).toBe("USER");
      expect(isInstanceAdmin(state)).toBe(false);
    });

    it("defaults to the instance role USER when the server does not send one", async () => {
      const state = await signInWith({id: "user-id", name: "User", accountType: "GOOGLE"});

      expect(state.auth.user?.instanceRole).toBe("USER");
      expect(isInstanceAdmin(state)).toBe(false);
    });

    it("never treats an anonymous account as instance admin", async () => {
      const state = await signInWith({id: "user-id", name: "Anonymous", accountType: "ANONYMOUS", instanceRole: "ADMIN"});

      expect(state.auth.user?.isAnonymous).toBe(true);
      expect(isInstanceAdmin(state)).toBe(false);
    });
  });
});
