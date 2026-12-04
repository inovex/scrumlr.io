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
