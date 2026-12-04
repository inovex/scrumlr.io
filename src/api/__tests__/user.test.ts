import {vi} from "vitest";
import {UserAPI} from "../user";

describe("UserAPI.editUser", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("never sends the instance role to the server", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({id: "user-id", name: "New name"}), {status: 200}));
    vi.stubGlobal("fetch", fetchMock);

    await UserAPI.editUser({id: "user-id", name: "New name", isAnonymous: false, instanceRole: "ADMIN"});

    const [, init] = fetchMock.mock.calls[0] as [URL, RequestInit];
    expect(init.method).toBe("PUT");
    const body = JSON.parse(init.body as string);
    expect(body).toMatchObject({id: "user-id", name: "New name"});
    expect(body).not.toHaveProperty("instanceRole");
  });
});
