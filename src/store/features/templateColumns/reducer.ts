import {createReducer} from "@reduxjs/toolkit";
import {DEFAULT_TEMPLATE} from "constants/templates";
import {TemplateColumnsState, TemplateColumn, StoredTemplateColumn} from "./types";
import {TemplateWithColumns} from "../templates/types";
import {
  createInstanceTemplate,
  deleteInstanceTemplate,
  deleteTemplate,
  getInstanceTemplates,
  getRecommendedTemplates,
  getTemplates,
  updateInstanceTemplate,
} from "../templates/thunks";
import {createTemplateColumn, deleteTemplateColumn, editTemplateColumn, getTemplateColumns} from "./thunks";

// Helper function to add metadata to the columns of the default template
// This function will assign an id, template id, and index to each column
function withMeta(columns: Omit<TemplateColumn, "id" | "template" | "index">[], templateId: string): TemplateColumn[] {
  return columns.map((col, idx) => ({
    ...col,
    id: `${templateId}-${idx}`,
    template: templateId,
    index: idx,
  }));
}

const defaultTemplateColumns = withMeta(DEFAULT_TEMPLATE.columns, DEFAULT_TEMPLATE.template.id);

const recommendedColumnsOf = (templates: TemplateWithColumns[]): StoredTemplateColumn[] =>
  templates.flatMap((twc) => (twc.columns ?? []).map((column) => ({...column, recommended: true})));

// replaces the columns of all recommended templates, keeps all other columns
const replaceRecommendedColumns = (state: TemplateColumnsState, templates: TemplateWithColumns[]): TemplateColumnsState => [
  ...state.filter((column) => !column.recommended),
  ...recommendedColumnsOf(templates),
];

// replaces the columns of a single recommended template
const replaceColumnsOfTemplate = (state: TemplateColumnsState, templateWithColumns: TemplateWithColumns): TemplateColumnsState => [
  ...state.filter((column) => column.template !== templateWithColumns.template.id),
  ...recommendedColumnsOf([templateWithColumns]),
];

const initialState: TemplateColumnsState = [...defaultTemplateColumns];

export const templateColumnsReducer = createReducer(initialState, (builder) => {
  builder
    // each full template has a column prop which is an array, so we need to map out the columns prop and also flatten the array.
    // columns of recommended templates are loaded separately and must not be overwritten here.
    .addCase(getTemplates.fulfilled, (state, action) => [...defaultTemplateColumns, ...state.filter((column) => column.recommended), ...action.payload.flatMap((c) => c.columns)])
    .addCase(getRecommendedTemplates.fulfilled, (state, action) => replaceRecommendedColumns(state, action.payload))
    .addCase(getInstanceTemplates.fulfilled, (state, action) => replaceRecommendedColumns(state, action.payload))
    .addCase(createInstanceTemplate.fulfilled, (state, action) => replaceColumnsOfTemplate(state, action.payload))
    .addCase(updateInstanceTemplate.fulfilled, (state, action) => replaceColumnsOfTemplate(state, action.payload))
    .addCase(deleteInstanceTemplate.fulfilled, (state, action) => state.filter((column) => column.template !== action.payload))
    // when retrieving template columns, update those which already exist and add the ones which don't
    // and return a new state in redux fashion
    .addCase(
      getTemplateColumns.fulfilled,
      (state, action) =>
        action.payload.reduce(
          (acc, tmplCol) => {
            const existingColumnIndex = acc.findIndex((a) => a.id === tmplCol.id);
            if (existingColumnIndex !== -1) {
              // exists, so overwrite the existing column
              acc[existingColumnIndex] = {...acc[existingColumnIndex], ...tmplCol};
            } else {
              // doesn't exist, so add the new column
              acc.push(tmplCol);
            }
            return acc;
          },
          [...state]
        ) // start with a copy of the existing state
    )
    .addCase(createTemplateColumn.fulfilled, (state, action) => [...state, action.payload.column])
    .addCase(editTemplateColumn.fulfilled, (state, action) => state.map((e) => (e.id === action.payload.id ? {...action.payload} : e)))
    .addCase(deleteTemplateColumn.fulfilled, (state, action) => state.filter((c) => c.id !== action.payload))
    .addCase(deleteTemplate.fulfilled, (state, action) => state.filter((column) => column.template !== action.payload));
});
