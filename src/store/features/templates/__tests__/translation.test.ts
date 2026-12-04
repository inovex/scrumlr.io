import i18n from "i18nTest";
import {isTranslatedTemplateText, translateTemplateText, translateTemplateWithColumns} from "../translation";
import {instanceTemplate, LEAN_COFFEE, loadTemplateTranslations, SPRINT_RETRO} from "./instanceTemplateFixtures";

// seeded column whose translation is intentionally empty in all languages
const EMPTY_TRANSLATION_KEY = "template.lean_coffee.column.actions.description";

describe("translation of template texts", () => {
  beforeAll(() => {
    loadTemplateTranslations();
  });

  it("translates the key of a seeded text", () => {
    expect(translateTemplateText("template.lean_coffee.name", i18n)).toBe("Lean Coffee");
  });

  it("returns an empty text instead of the key when the translation of a seeded text is empty", () => {
    expect(translateTemplateText(EMPTY_TRANSLATION_KEY, i18n)).toBe("");
  });

  it("still treats a seeded text with an empty translation as translated automatically", () => {
    expect(isTranslatedTemplateText(EMPTY_TRANSLATION_KEY, i18n)).toBe(true);
  });

  it("returns plain text of administrators unchanged, also with separators of i18next", () => {
    expect(translateTemplateText("Retro: Sprint 4.2", i18n)).toBe("Retro: Sprint 4.2");
    expect(translateTemplateText("", i18n)).toBe("");
  });

  it("never returns a key for any column of a seeded template, also for empty translations", () => {
    const seeded = {
      ...LEAN_COFFEE,
      columns: LEAN_COFFEE.columns.map((column, index) => ({
        ...column,
        description: index === 0 ? "template.lean_coffee.column.lean_coffee.description" : EMPTY_TRANSLATION_KEY,
      })),
    };

    const translated = translateTemplateWithColumns(seeded, i18n);

    expect(translated.columns.map((column) => column.description)).toEqual(["Collect topics, ideas, and questions.", ""]);
    expect(translated.columns.map((column) => column.name)).toEqual(["Lean Coffee", "Actions"]);
  });

  it("keeps plain texts of all parts of a template written by an administrator", () => {
    const own = instanceTemplate("own-id", SPRINT_RETRO.template.name, ["Q&A: open points."], "Status: done. Really.");

    const translated = translateTemplateWithColumns(own, i18n);

    expect(translated.template.name).toBe("Retro: Sprint 4.2");
    expect(translated.template.description).toBe("Status: done. Really.");
    expect(translated.columns[0].name).toBe("Q&A: open points.");
  });
});
