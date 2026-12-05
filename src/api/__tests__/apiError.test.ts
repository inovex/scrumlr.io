import {ApiError, toApiError} from "../apiError";

describe("toApiError", () => {
  it("carries the status and the machine readable code from the JSON body", async () => {
    const response = new Response(JSON.stringify({status: "Unprocessable Entity", error: "no login method left", code: "NO_LOGIN_METHOD"}), {status: 422});

    const error = await toApiError(response, "unable to update settings");

    expect(error).toBeInstanceOf(ApiError);
    expect(error).toBeInstanceOf(Error);
    expect(error.status).toBe(422);
    expect(error.code).toBe("NO_LOGIN_METHOD");
    expect(error.message).toContain("unable to update settings");
  });

  it("has no code when the error body does not contain one", async () => {
    const response = new Response(JSON.stringify({status: "Forbidden", error: "forbidden"}), {status: 403});

    const error = await toApiError(response, "unable to load settings");

    expect(error.status).toBe(403);
    expect(error.code).toBeUndefined();
  });

  it("has no code but keeps the status when the body is not JSON", async () => {
    const response = new Response("<html>bad gateway</html>", {status: 502});

    const error = await toApiError(response, "unable to load settings");

    expect(error.status).toBe(502);
    expect(error.code).toBeUndefined();
  });

  it("has no code but keeps the status when the body is empty", async () => {
    const error = await toApiError(new Response(null, {status: 404}), "unable to delete template");

    expect(error.status).toBe(404);
    expect(error.code).toBeUndefined();
  });
});

describe("toApiError with additional fields of the error body", () => {
  const plan = {
    planVersion: "v2",
    counts: {notes: 1, votes: 2, reactions: 3, templates: 0, boards: 1, foreignVotesOnNotes: 0, foreignReactionsOnNotes: 0},
    soleOwnerBoards: [],
    backupNotice: {key: "Admin.UsersData.backupNotice.general", days: null},
  };
  const receipt = {auditId: "6a1d2c3b-7777-4e8f-9a0b-0000000000ff", userId: "9b1e5d2c-3333-4a4b-9c8d-0000000044aa", deletedAt: "2026-12-04T14:32:00Z", actorLabel: "Anna K."};

  it("carries the current plan of an outdated deletion", async () => {
    const response = new Response(JSON.stringify({status: "Conflict", error: "plan outdated", code: "DELETION_PLAN_OUTDATED", currentPlan: plan}), {status: 409});

    const error = await toApiError(response, "unable to delete user");

    expect(error).toMatchObject({status: 409, code: "DELETION_PLAN_OUTDATED", currentPlan: plan});
  });

  it("carries the receipt of an earlier deletion", async () => {
    const response = new Response(JSON.stringify({status: "Gone", error: "already deleted", code: "USER_ALREADY_DELETED", receipt}), {status: 410});

    const error = await toApiError(response, "unable to delete user");

    expect(error).toMatchObject({status: 410, code: "USER_ALREADY_DELETED", receipt});
  });

  it("has neither plan nor receipt when the body contains none", async () => {
    const response = new Response(JSON.stringify({status: "Conflict", error: "conflict", code: "SOMETHING_ELSE"}), {status: 409});

    const error = await toApiError(response, "unable to delete user");

    expect(error).not.toHaveProperty("currentPlan", expect.anything());
    expect(error).not.toHaveProperty("receipt", expect.anything());
  });

  it("ignores a plan or receipt that is no object", async () => {
    const response = new Response(JSON.stringify({status: "Gone", error: "gone", code: "USER_ALREADY_DELETED", receipt: "deleted", currentPlan: 42}), {status: 410});

    const error = await toApiError(response, "unable to delete user");

    expect(error.code).toBe("USER_ALREADY_DELETED");
    expect(error).not.toHaveProperty("currentPlan", expect.anything());
    expect(error).not.toHaveProperty("receipt", expect.anything());
  });
});

describe("toApiError when the signed in account was deleted", () => {
  const userDeleted = () => new Response(JSON.stringify({status: "Unauthorized.", error: "user does not exist", code: "USER_DELETED"}), {status: 401});

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("sends the person to the homepage with the hint that the account was deleted", async () => {
    const replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);

    await toApiError(userDeleted(), "unable to load board");

    expect(replace).toHaveBeenCalledOnce();
    expect(replace).toHaveBeenCalledWith("/?accountDeleted=true");
  });

  it("still returns the error, so callers stop what they were doing", async () => {
    vi.spyOn(window.location, "replace").mockImplementation(() => undefined);

    const error = await toApiError(userDeleted(), "unable to load board");

    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({status: 401, code: "USER_DELETED"});
  });

  it.each([
    ["a 401 without code (e.g. an expired sign-in)", new Response(JSON.stringify({status: "Unauthorized.", error: "unauthorized"}), {status: 401})],
    ["a 401 without body", new Response(null, {status: 401})],
    ["a 401 with another code", new Response(JSON.stringify({status: "Unauthorized.", error: "x", code: "SESSION_EXPIRED"}), {status: 401})],
    ["another status with the code USER_DELETED", new Response(JSON.stringify({status: "Forbidden", error: "x", code: "USER_DELETED"}), {status: 403})],
  ])("leaves the person where they are on %s", async (_name, response) => {
    const replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);

    const error = await toApiError(response, "unable to load board");

    expect(replace).not.toHaveBeenCalled();
    expect(error.status).toBe(response.status);
  });
});
