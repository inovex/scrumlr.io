import {createAsyncThunk, unwrapResult} from "@reduxjs/toolkit";
import {ApplicationState} from "store";
import {API} from "api";
import i18n from "i18n";
import {Toast} from "utils/Toast";
import {Template, TemplateWithColumns} from "./types";
import {getTemplateColumns} from "../templateColumns/thunks";
import {InstanceTemplateRequest} from "../instanceSettings/types";

export const getTemplates = createAsyncThunk<TemplateWithColumns[], void, {state: ApplicationState}>("templates/getTemplates", async () => {
  const templates = await API.getTemplates();
  return templates;
});

export const createTemplateWithColumns = createAsyncThunk<Template, TemplateWithColumns, {state: ApplicationState}>(
  "templates/createTemplateWithColumns",
  async (payload, {dispatch}) => {
    const template = await API.createTemplate(payload);
    // after creating, we need to retrieve the columns from backend and add them to the state,
    // since the columns aren't returned by the createTemplate request.
    dispatch(getTemplateColumns(template.id));
    return template;
  }
);

export const editTemplate = createAsyncThunk<Template, {id: string; overwrite: Partial<Template>}, {state: ApplicationState}>("templates/editTemplate", async (payload) => {
  const template = await API.editTemplate(payload.id, payload.overwrite);
  return template;
});

// await can be removed if `result.unwrap()` is returned instead
export const setTemplateFavourite = createAsyncThunk<Template, {id: string; favourite: boolean}, {state: ApplicationState}>(
  "templates/setTemplateFavourite",
  async (payload, {dispatch}) => {
    const result = await dispatch(
      editTemplate({
        id: payload.id,
        overwrite: {
          favourite: payload.favourite,
        },
      })
    );
    return unwrapResult(result);
  }
);

export const deleteTemplate = createAsyncThunk<string, {id: string}, {state: ApplicationState}>("templates/deleteTemplate", async (payload) => {
  await API.deleteTemplate(payload.id);
  return payload.id; // return former id to remove entries from store
});

// Recommended templates of this instance (GET /templates/recommended), stored as RECOMMENDED templates.
// There is deliberately no fallback to bundled templates: on failure an error is shown and no recommended templates are offered.
export const getRecommendedTemplates = createAsyncThunk<TemplateWithColumns[], void, {state: ApplicationState}>(
  "templates/getRecommendedTemplates",
  async (_payload, {dispatch}) => {
    try {
      return await API.getRecommendedTemplates();
    } catch (error) {
      Toast.error({
        title: i18n.t("Error.getRecommendedTemplates"),
        buttons: [i18n.t("Error.retry")],
        firstButtonOnClick: () => dispatch(getRecommendedTemplates()),
      });
      throw error;
    }
  }
);

// Administration of the instance templates (/admin/templates); they are the RECOMMENDED templates in the store.
export const getInstanceTemplates = createAsyncThunk<TemplateWithColumns[], void, {state: ApplicationState}>("templates/getInstanceTemplates", async () =>
  API.getInstanceTemplates()
);

export const createInstanceTemplate = createAsyncThunk<TemplateWithColumns, InstanceTemplateRequest, {state: ApplicationState}>("templates/createInstanceTemplate", async (body) =>
  API.createInstanceTemplate(body)
);

// replaces template and columns completely
export const updateInstanceTemplate = createAsyncThunk<TemplateWithColumns, {id: string; body: InstanceTemplateRequest}, {state: ApplicationState}>(
  "templates/updateInstanceTemplate",
  async ({id, body}) => API.updateInstanceTemplate(id, body)
);

// resolves with the id of the deleted template
export const deleteInstanceTemplate = createAsyncThunk<string, string, {state: ApplicationState}>("templates/deleteInstanceTemplate", async (id) => {
  await API.deleteInstanceTemplate(id);
  return id;
});
