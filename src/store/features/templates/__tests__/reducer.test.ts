import {RECOMMENDED_FAVOURITES_KEY} from "constants/storage";
import {DEFAULT_TEMPLATE_ID} from "constants/templates";
import getTestStore from "utils/test/getTestStore";
import {templateColumnsReducer} from "store/features/templateColumns";
import {
  createInstanceTemplate,
  deleteInstanceTemplate,
  getRecommendedTemplates,
  getTemplates,
  templatesReducer,
  toggleRecommendedFavourite,
  updateInstanceTemplate,
} from "store/features/templates";
import {instanceTemplate, LEAN_COFFEE, TEAM_RETRO} from "./instanceTemplateFixtures";

const CUSTOM_TEMPLATE_ID = "test-templates-id-1";

const recommendedTemplates = (store: ReturnType<typeof getTestStore>) => store.getState().templates.filter((template) => template.type === "RECOMMENDED");

const columnNamesOf = (store: ReturnType<typeof getTestStore>, templateId: string) =>
  store
    .getState()
    .templateColumns.filter((column) => column.template === templateId)
    .toSorted((a, b) => a.index - b.index)
    .map((column) => column.name);

describe("recommended templates in the store", () => {
  afterEach(() => {
    localStorage.removeItem(RECOMMENDED_FAVOURITES_KEY);
  });

  it("starts without recommended templates, only with the template used to create new ones", () => {
    const templates = templatesReducer(undefined, {type: "@@INIT"});
    const columns = templateColumnsReducer(undefined, {type: "@@INIT"});

    expect(templates.map((template) => template.id)).toEqual([DEFAULT_TEMPLATE_ID]);
    expect(columns.every((column) => column.template === DEFAULT_TEMPLATE_ID)).toBe(true);
  });

  it("stores the recommended templates loaded from the server as RECOMMENDED templates with their columns", () => {
    const store = getTestStore();

    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE, TEAM_RETRO], "request-id"));

    expect(recommendedTemplates(store).map((template) => template.id)).toEqual([LEAN_COFFEE.template.id, TEAM_RETRO.template.id]);
    expect(recommendedTemplates(store).map((template) => template.name)).toEqual(["template.lean_coffee.name", "Team Retro"]);
    expect(columnNamesOf(store, TEAM_RETRO.template.id)).toEqual(["Went well", "To improve"]);
    expect(columnNamesOf(store, LEAN_COFFEE.template.id)).toEqual(["template.lean_coffee.column.lean_coffee.name", "template.lean_coffee.column.actions.name"]);
  });

  it("keeps the custom templates and the template used to create new ones when recommended templates are loaded", () => {
    const store = getTestStore();

    store.dispatch(getRecommendedTemplates.fulfilled([TEAM_RETRO], "request-id"));

    const ids = store.getState().templates.map((template) => template.id);
    expect(ids).toContain(DEFAULT_TEMPLATE_ID);
    expect(ids).toContain(CUSTOM_TEMPLATE_ID);
    expect(columnNamesOf(store, CUSTOM_TEMPLATE_ID)).toEqual(["sample templates col name 1", "sample templates col name 2"]);
  });

  it("replaces previously loaded recommended templates and their columns", () => {
    const store = getTestStore();
    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE, TEAM_RETRO], "first-request"));

    store.dispatch(getRecommendedTemplates.fulfilled([TEAM_RETRO], "second-request"));

    expect(recommendedTemplates(store).map((template) => template.id)).toEqual([TEAM_RETRO.template.id]);
    expect(columnNamesOf(store, LEAN_COFFEE.template.id)).toEqual([]);
    expect(columnNamesOf(store, TEAM_RETRO.template.id)).toEqual(["Went well", "To improve"]);
  });

  it("has no recommended templates when the server returns an empty list", () => {
    const store = getTestStore();
    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE], "first-request"));

    store.dispatch(getRecommendedTemplates.fulfilled([], "second-request"));

    expect(recommendedTemplates(store)).toEqual([]);
    expect(columnNamesOf(store, LEAN_COFFEE.template.id)).toEqual([]);
  });

  it("keeps the recommended templates and their columns when the custom templates are loaded afterwards", () => {
    const store = getTestStore();
    store.dispatch(getRecommendedTemplates.fulfilled([TEAM_RETRO], "recommended-request"));
    const custom = instanceTemplate("custom-template-id", "My template", ["Mine"]);

    store.dispatch(getTemplates.fulfilled([custom], "custom-request"));

    expect(recommendedTemplates(store).map((template) => template.id)).toEqual([TEAM_RETRO.template.id]);
    expect(columnNamesOf(store, TEAM_RETRO.template.id)).toEqual(["Went well", "To improve"]);
    expect(columnNamesOf(store, "custom-template-id")).toEqual(["Mine"]);
  });

  it("marks recommended templates as favourite whose id was stored as favourite", () => {
    localStorage.setItem(RECOMMENDED_FAVOURITES_KEY, JSON.stringify([TEAM_RETRO.template.id]));
    const store = getTestStore();

    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE, TEAM_RETRO], "request-id"));

    const favourites = recommendedTemplates(store)
      .filter((template) => template.favourite)
      .map((template) => template.id);
    expect(favourites).toEqual([TEAM_RETRO.template.id]);
  });

  it("remembers a recommended template marked as favourite by its id", () => {
    const store = getTestStore();
    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE, TEAM_RETRO], "request-id"));

    store.dispatch(toggleRecommendedFavourite(TEAM_RETRO.template.id));

    expect(localStorage.getItem(RECOMMENDED_FAVOURITES_KEY)).toContain(TEAM_RETRO.template.id);
    expect(localStorage.getItem(RECOMMENDED_FAVOURITES_KEY)).not.toContain(LEAN_COFFEE.template.id);
  });
});

describe("instance templates in the store", () => {
  const body = {template: {name: "Team Retro", description: "Our own format"}, columns: []};

  it("adds a created instance template as recommended template with its columns", () => {
    const store = getTestStore();
    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE], "load-request"));

    store.dispatch(createInstanceTemplate.fulfilled(TEAM_RETRO, "create-request", body));

    expect(recommendedTemplates(store).map((template) => template.id)).toEqual([LEAN_COFFEE.template.id, TEAM_RETRO.template.id]);
    expect(columnNamesOf(store, TEAM_RETRO.template.id)).toEqual(["Went well", "To improve"]);
  });

  it("replaces name, description and all columns of an updated instance template", () => {
    const store = getTestStore();
    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE, TEAM_RETRO], "load-request"));
    const updated = instanceTemplate(TEAM_RETRO.template.id, "Team Retro 2", ["Keep"], "Shorter");

    store.dispatch(updateInstanceTemplate.fulfilled(updated, "update-request", {id: TEAM_RETRO.template.id, body}));

    const template = recommendedTemplates(store).find((candidate) => candidate.id === TEAM_RETRO.template.id);
    expect(template).toMatchObject({name: "Team Retro 2", description: "Shorter", type: "RECOMMENDED"});
    expect(columnNamesOf(store, TEAM_RETRO.template.id)).toEqual(["Keep"]);
    // other templates are not touched
    expect(columnNamesOf(store, LEAN_COFFEE.template.id)).toHaveLength(2);
  });

  it("removes a deleted instance template and its columns", () => {
    const store = getTestStore();
    store.dispatch(getRecommendedTemplates.fulfilled([LEAN_COFFEE, TEAM_RETRO], "load-request"));

    store.dispatch(deleteInstanceTemplate.fulfilled(TEAM_RETRO.template.id, "delete-request", TEAM_RETRO.template.id));

    expect(recommendedTemplates(store).map((template) => template.id)).toEqual([LEAN_COFFEE.template.id]);
    expect(columnNamesOf(store, TEAM_RETRO.template.id)).toEqual([]);
  });
});
