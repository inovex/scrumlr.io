import fs from "fs";
import {join} from "path";

type Translation = {[key: string]: string | Translation};

// keys that are allowed to be missing in a language (it falls back to english)
const ALLOWED_MISSING_KEYS: Record<string, string[]> = {
  es: ["CookiePolicy.body"],
};

/**
 * Returns the dot separated paths of all leaf keys (texts) of a translation, at any depth.
 */
const leafKeys = (translation: Translation, prefix = ""): string[] =>
  Object.entries(translation).flatMap(([key, value]) => {
    const path = prefix ? `${prefix}.${key}` : key;
    return typeof value === "object" && value !== null ? leafKeys(value, path) : [path];
  });

describe("locales", () => {
  const i18nPath = join(__dirname, "../i18n/");
  const translation = JSON.parse(fs.readFileSync(join(i18nPath, "en/translation.json")).toString()) as Translation;
  const englishKeys = leafKeys(translation);

  fs.readdirSync(i18nPath).forEach((languageCode) => {
    const languageFolderPath = join(i18nPath, languageCode);

    // Only validate locale directories that actually provide a translation file.
    const hasTranslation = fs.existsSync(join(languageFolderPath, "translation.json"));

    if (hasTranslation && languageCode !== "en") {
      const anotherTranslation = JSON.parse(fs.readFileSync(join(languageFolderPath, "translation.json")).toString()) as Translation;
      const otherKeys = new Set(leafKeys(anotherTranslation));
      const allowedMissing = ALLOWED_MISSING_KEYS[languageCode] ?? [];

      Object.keys(translation).forEach((topLevelKey) => {
        test(`all nested keys of '${topLevelKey}' are translated for lang '${languageCode}'`, () => {
          const missing = englishKeys.filter((key) => (key === topLevelKey || key.startsWith(`${topLevelKey}.`)) && !otherKeys.has(key) && !allowedMissing.includes(key));

          expect(missing).toEqual([]);
        });
      });

      test(`lang '${languageCode}' contains no keys that are unknown in english`, () => {
        const englishKeySet = new Set(englishKeys);
        const unknown = [...otherKeys].filter((key) => !englishKeySet.has(key));

        expect(unknown).toEqual([]);
      });
    }
  });
});
