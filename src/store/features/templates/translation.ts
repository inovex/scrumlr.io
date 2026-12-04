import i18next, {i18n as I18n} from "i18next";
import {dynamicTemplatesKey} from "utils/i18n";
import {TemplateWithColumns} from "./types";

/**
 * Texts of recommended templates are either keys of the `templates` namespace (seeded templates)
 * or plain text written by an administrator. Only existing keys are translated; everything else,
 * including plain text containing the namespace or key separators of i18next (`:` and `.`), is returned unchanged.
 *
 * @param text name or description of a template or a template column
 * @param i18n the i18n instance to translate with
 */
export const translateTemplateText = (text: string, i18n: I18n = i18next): string => {
  if (!text) return text;
  const key = dynamicTemplatesKey(text);
  // the separators are disabled for the check, so plain text like "Retro: Sprint 4.2" is never read as a namespace
  if (!i18n.exists(key, {ns: "templates", nsSeparator: false})) return text;
  return String(i18n.t(key, {ns: "templates", nsSeparator: false}));
};

/** Whether the text is a key of the `templates` namespace, i.e. the text of a seeded template that is translated automatically. */
export const isTranslatedTemplateText = (text: string, i18n: I18n = i18next) => !!text && i18n.exists(dynamicTemplatesKey(text), {ns: "templates", nsSeparator: false});

/** Translates name and description of the template and of all its columns (see {@link translateTemplateText}). */
export const translateTemplateWithColumns = (templateWithColumns: TemplateWithColumns, i18n: I18n = i18next): TemplateWithColumns => ({
  template: {
    ...templateWithColumns.template,
    name: translateTemplateText(templateWithColumns.template.name, i18n),
    description: translateTemplateText(templateWithColumns.template.description, i18n),
  },
  columns: templateWithColumns.columns.map((column) => ({
    ...column,
    name: translateTemplateText(column.name, i18n),
    description: translateTemplateText(column.description, i18n),
  })),
});
