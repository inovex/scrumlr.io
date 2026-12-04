import {Mock} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import {Toast} from "utils/Toast";
import getTestStore from "utils/test/getTestStore";
import {createInstanceTemplate, deleteInstanceTemplate, getInstanceTemplates, getRecommendedTemplates, updateInstanceTemplate} from "store/features/templates";
import {InstanceTemplateRequest} from "store/features/instanceSettings/types";
import {instanceTemplate, LEAN_COFFEE, TEAM_RETRO} from "./instanceTemplateFixtures";

vi.mock("api", () => ({
  API: {
    getRecommendedTemplates: vi.fn(),
    getInstanceTemplates: vi.fn(),
    createInstanceTemplate: vi.fn(),
    updateInstanceTemplate: vi.fn(),
    deleteInstanceTemplate: vi.fn(),
  },
}));
vi.mock("utils/Toast", () => ({Toast: {error: vi.fn(), success: vi.fn(), info: vi.fn()}}));

const recommendedIds = (store: ReturnType<typeof getTestStore>) =>
  store
    .getState()
    .templates.filter((template) => template.type === "RECOMMENDED")
    .map((template) => template.id);

const request: InstanceTemplateRequest = {
  template: {name: "Team Retro", description: "Our own format"},
  columns: [
    {name: "Went well", description: "", color: "backlog-blue", visible: true, index: 0},
    {name: "To improve", description: "", color: "planning-pink", visible: true, index: 1},
  ],
};

describe("recommended templates thunks", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("loads the recommended templates of the instance from the server", async () => {
    (API.getRecommendedTemplates as Mock).mockResolvedValue([LEAN_COFFEE, TEAM_RETRO]);
    const store = getTestStore();

    await store.dispatch(getRecommendedTemplates());

    expect(API.getRecommendedTemplates).toHaveBeenCalledTimes(1);
    expect(recommendedIds(store)).toEqual([LEAN_COFFEE.template.id, TEAM_RETRO.template.id]);
  });

  it("shows an error and offers no recommended templates when loading them fails", async () => {
    (API.getRecommendedTemplates as Mock).mockRejectedValue(new ApiError("unable to get recommended templates", 500));
    const store = getTestStore();

    const result = await store.dispatch(getRecommendedTemplates());

    expect(result.meta.requestStatus).toBe("rejected");
    expect(Toast.error).toHaveBeenCalledTimes(1);
    expect(recommendedIds(store)).toEqual([]);
  });
});

describe("instance templates thunks", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("loads the instance templates for the administration", async () => {
    (API.getInstanceTemplates as Mock).mockResolvedValue([TEAM_RETRO]);
    const store = getTestStore();

    await store.dispatch(getInstanceTemplates());

    expect(API.getInstanceTemplates).toHaveBeenCalledTimes(1);
    expect(recommendedIds(store)).toEqual([TEAM_RETRO.template.id]);
  });

  it("rejects when loading the instance templates fails", async () => {
    (API.getInstanceTemplates as Mock).mockRejectedValue(new ApiError("unable to load instance templates", 500));
    const store = getTestStore();

    const result = await store.dispatch(getInstanceTemplates());

    expect(result.meta.requestStatus).toBe("rejected");
  });

  it("sends name, description and columns of a new instance template and adds the created template", async () => {
    (API.createInstanceTemplate as Mock).mockResolvedValue(TEAM_RETRO);
    const store = getTestStore();

    await store.dispatch(createInstanceTemplate(request));

    expect(API.createInstanceTemplate).toHaveBeenCalledWith(request);
    expect(recommendedIds(store)).toEqual([TEAM_RETRO.template.id]);
  });

  it("replaces an instance template completely on the server", async () => {
    const updated = instanceTemplate(TEAM_RETRO.template.id, "Team Retro", ["Went well", "To improve"], "Our own format");
    (API.getInstanceTemplates as Mock).mockResolvedValue([TEAM_RETRO]);
    (API.updateInstanceTemplate as Mock).mockResolvedValue(updated);
    const store = getTestStore();
    await store.dispatch(getInstanceTemplates());

    await store.dispatch(updateInstanceTemplate({id: TEAM_RETRO.template.id, body: request}));

    expect(API.updateInstanceTemplate).toHaveBeenCalledWith(TEAM_RETRO.template.id, request);
  });

  it("deletes an instance template on the server and removes it", async () => {
    (API.getInstanceTemplates as Mock).mockResolvedValue([LEAN_COFFEE, TEAM_RETRO]);
    (API.deleteInstanceTemplate as Mock).mockResolvedValue(undefined);
    const store = getTestStore();
    await store.dispatch(getInstanceTemplates());

    await store.dispatch(deleteInstanceTemplate(TEAM_RETRO.template.id));

    expect(API.deleteInstanceTemplate).toHaveBeenCalledWith(TEAM_RETRO.template.id);
    expect(recommendedIds(store)).toEqual([LEAN_COFFEE.template.id]);
  });

  it("keeps an instance template when deleting it fails", async () => {
    (API.getInstanceTemplates as Mock).mockResolvedValue([LEAN_COFFEE, TEAM_RETRO]);
    (API.deleteInstanceTemplate as Mock).mockRejectedValue(new ApiError("unable to delete instance template", 500));
    const store = getTestStore();
    await store.dispatch(getInstanceTemplates());

    const result = await store.dispatch(deleteInstanceTemplate(TEAM_RETRO.template.id));

    expect(result.meta.requestStatus).toBe("rejected");
    expect(recommendedIds(store)).toEqual([LEAN_COFFEE.template.id, TEAM_RETRO.template.id]);
  });
});
