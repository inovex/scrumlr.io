import {AuthAPI} from "../auth";

const respondWith = (response: Response) => vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response));

describe("AuthAPI.getCurrentUser", () => {
  let replace: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);
  });

  afterEach(() => {
    window.history.replaceState({}, "", "/");
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("returns the signed in user", async () => {
    respondWith(new Response(JSON.stringify({id: "user-id", name: "Max"}), {status: 200}));

    await expect(AuthAPI.getCurrentUser()).resolves.toEqual({id: "user-id", name: "Max"});
    expect(replace).not.toHaveBeenCalled();
  });

  it("sends a person whose account was deleted to the homepage with the hint", async () => {
    respondWith(new Response(JSON.stringify({status: "Unauthorized.", error: "user does not exist", code: "USER_DELETED"}), {status: 401}));

    await expect(AuthAPI.getCurrentUser()).resolves.toBeUndefined();
    expect(replace).toHaveBeenCalledWith("/?accountDeleted=true");
  });

  it("doesn't redirect again when the homepage with the hint loads the user", async () => {
    window.history.replaceState({}, "", "/?accountDeleted=true");
    respondWith(new Response(JSON.stringify({status: "Unauthorized.", error: "user does not exist", code: "USER_DELETED"}), {status: 401}));

    await expect(AuthAPI.getCurrentUser()).resolves.toBeUndefined();
    expect(replace).not.toHaveBeenCalled();
  });

  it("returns no user without redirect when nobody is signed in", async () => {
    respondWith(new Response(JSON.stringify({status: "Unauthorized.", error: "unauthorized"}), {status: 401}));

    await expect(AuthAPI.getCurrentUser()).resolves.toBeUndefined();
    expect(replace).not.toHaveBeenCalled();
  });
});
