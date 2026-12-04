import {vi} from "vitest";
import {TemplateWithColumns} from "store/features/templates/types";
import {TemplatesAPI} from "../templates";
import {ApiError} from "../apiError";
import {buildUrl} from "../index";

describe("TemplatesAPI.getRecommendedTemplates", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it("loads the instance's recommended templates with credentials", async () => {
    const recommended = [
      {
        template: {id: "t1", creator: null, name: "leanCoffee.name", description: "leanCoffee.description", favourite: false, createdAt: "", modifiedAt: ""},
        columns: [{id: "c1", template: "t1", name: "leanCoffee.columns.toDiscuss.name", description: "", color: "backlog-blue", visible: true, index: 0}],
      },
    ] as unknown as TemplateWithColumns[];
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify(recommended), {status: 200}));
    vi.stubGlobal("fetch", fetchMock);

    await expect(TemplatesAPI.getRecommendedTemplates()).resolves.toEqual(recommended);

    const [url, init] = fetchMock.mock.calls[0] as [URL, RequestInit | undefined];
    expect(String(url)).toBe(buildUrl("./templates/recommended").toString());
    expect(init?.method ?? "GET").toBe("GET");
    expect(init?.credentials).toBe("include");
  });

  it("throws an ApiError with the status when loading fails", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({status: "Unauthorized", error: "not logged in"}), {status: 401})));

    const error = await TemplatesAPI.getRecommendedTemplates().catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({status: 401});
  });
});
