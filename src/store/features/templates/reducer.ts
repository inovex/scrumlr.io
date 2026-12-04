import {RECOMMENDED_FAVOURITES_KEY} from "constants/storage";
import {createReducer, createAction} from "@reduxjs/toolkit";
import {DEFAULT_TEMPLATE} from "constants/templates";
import {getFromStorage, saveToStorage} from "utils/storage";
import {TemplatesState, Template, TemplateWithColumns} from "./types";
import {
  createInstanceTemplate,
  createTemplateWithColumns,
  deleteInstanceTemplate,
  deleteTemplate,
  editTemplate,
  getInstanceTemplates,
  getRecommendedTemplates,
  getTemplates,
  updateInstanceTemplate,
} from "./thunks";

// both this and templateColumns reducer don't have an empty state.
// the reason for this is the fact the template/templateColumn logic for reordering is handled partly by the reducer.
// therefore, they need to be in the state at all times so they can be accessed

// recommended templates are the templates of the instance, loaded from the server.
// whether one is a favourite is stored locally by its id.
const toRecommendedTemplate = ({template}: TemplateWithColumns, favouriteIds: string[]): Template => ({
  ...template,
  favourite: favouriteIds.includes(template.id),
  type: "RECOMMENDED",
});

const recommendedFavouriteIds = () => getFromStorage<string[]>(RECOMMENDED_FAVOURITES_KEY) ?? [];

const isRecommended = (template: Template) => template.type === "RECOMMENDED";

// replaces all recommended templates, keeps the custom templates and the template used to create new ones
const replaceRecommended = (state: TemplatesState, recommended: TemplateWithColumns[]): TemplatesState => {
  const favouriteIds = recommendedFavouriteIds();
  return [...state.filter((template) => !isRecommended(template)), ...recommended.map((twc) => toRecommendedTemplate(twc, favouriteIds))];
};

const initialState: TemplatesState = [DEFAULT_TEMPLATE.template];

export const toggleRecommendedFavourite = createAction<string>("templates/toggleRecommendedFavourite");

export const templatesReducer = createReducer(initialState, (builder) => {
  builder
    // don't forget to re-add default template even after as it's still needed to create new templates.
    // recommended templates are loaded separately and must not be overwritten here.
    .addCase(getTemplates.fulfilled, (state, action) => [
      DEFAULT_TEMPLATE.template,
      ...state.filter(isRecommended),
      ...action.payload.map((twc) => ({...twc.template, type: "CUSTOM"}) as Template),
    ])
    .addCase(getRecommendedTemplates.fulfilled, (state, action) => replaceRecommended(state, action.payload))
    .addCase(getInstanceTemplates.fulfilled, (state, action) => replaceRecommended(state, action.payload))
    .addCase(createInstanceTemplate.fulfilled, (state, action) => [...state, toRecommendedTemplate(action.payload, recommendedFavouriteIds())])
    .addCase(updateInstanceTemplate.fulfilled, (state, action) =>
      state.map((template) => (template.id === action.payload.template.id ? {...action.payload.template, favourite: template.favourite, type: "RECOMMENDED"} : template))
    )
    .addCase(deleteInstanceTemplate.fulfilled, (state, action) => state.filter((template) => template.id !== action.payload))
    .addCase(editTemplate.fulfilled, (state, action) =>
      state.map(
        (t) => (t.id === action.payload.id ? {...action.payload, type: t.type} : t) // preserve type
      )
    )
    .addCase(createTemplateWithColumns.fulfilled, (state, action) => [...state, {...action.payload, type: "CUSTOM"}])
    .addCase(deleteTemplate.fulfilled, (state, action) => state.filter((template) => template.id !== action.payload))
    .addCase(toggleRecommendedFavourite, (state, action) => {
      const newState = state.map((t) => (t.id === action.payload ? {...t, favourite: !t.favourite} : t));
      const favIds = newState.filter((t) => t.type === "RECOMMENDED" && t.favourite).map((t) => t.id);
      saveToStorage(RECOMMENDED_FAVOURITES_KEY, JSON.stringify(favIds));
      return newState;
    });
});
