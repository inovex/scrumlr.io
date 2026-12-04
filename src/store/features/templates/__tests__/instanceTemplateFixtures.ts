import i18n from "i18next";
import templatesEn from "i18n/en/templates.json";
import {TemplateWithColumns} from "store/features/templates/types";

/**
 * An instance template as the server sends it (GET /templates/recommended, /admin/templates):
 * without `type` and without a creator.
 */
export const instanceTemplate = (id: string, name: string, columnNames: string[], description = ""): TemplateWithColumns =>
  ({
    template: {
      id,
      creator: null,
      name,
      description,
      favourite: false,
      createdAt: "2026-11-01T10:00:00Z",
      modifiedAt: "2026-11-01T10:00:00Z",
    },
    columns: columnNames.map((columnName, index) => ({
      id: `${id}-column-${index}`,
      template: id,
      name: columnName,
      description: "",
      color: index % 2 === 0 ? "backlog-blue" : "planning-pink",
      visible: true,
      index,
    })),
  }) as unknown as TemplateWithColumns;

// seeded template: texts are keys of the templates namespace
export const LEAN_COFFEE = instanceTemplate(
  "4b0f8a4e-0000-4000-8000-000000000001",
  "template.lean_coffee.name",
  ["template.lean_coffee.column.lean_coffee.name", "template.lean_coffee.column.actions.name"],
  "template.lean_coffee.description"
);

// seeded template whose translation differs from its key not only by separators
export const QUICK_REVIEW = instanceTemplate("4b0f8a4e-0000-4000-8000-000000000002", "template.quick_review.name", [
  "template.quick_review.column.positive.name",
  "template.quick_review.column.negative.name",
]);

// template written by an administrator: plain text
export const TEAM_RETRO = instanceTemplate("9c1d2e3f-0000-4000-8000-000000000003", "Team Retro", ["Went well", "To improve"], "Our own format");

// plain text containing the namespace and key separators of i18next
export const SPRINT_RETRO = instanceTemplate("9c1d2e3f-0000-4000-8000-000000000004", "Retro: Sprint 4.2", ["Q&A: open points.", "Next steps"], "Status: done. Really.");

/** Makes the template translations available to the i18n instance used in tests. */
export const loadTemplateTranslations = () => {
  i18n.addResourceBundle("en", "templates", templatesEn, true, true);
};
