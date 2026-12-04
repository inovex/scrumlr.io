// same rule as the server: the id is a path segment of `/login/{id}` and of the redirect URL
export const PROVIDER_ID_PATTERN = /^[a-z][a-z0-9-]{1,31}$/;
export const PROVIDER_ID_MAX_LENGTH = 32;

const TRANSLITERATIONS: Record<string, string> = {ä: "ae", ö: "oe", ü: "ue", ß: "ss"};

export const isValidProviderId = (id: string) => PROVIDER_ID_PATTERN.test(id);

/**
 * Suggests a provider id for a display name: lowercase, German umlauts transliterated,
 * every run of other characters replaced by a single hyphen, no hyphens at the start or end.
 * The suggestion can still be invalid (e.g. too short or starting with a digit); it is checked like a typed id.
 */
export const deriveProviderId = (name: string) =>
  name
    .toLowerCase()
    .replace(/[äöüß]/g, (character) => TRANSLITERATIONS[character])
    .replace(/[^a-z0-9]+/g, "-")
    .slice(0, PROVIDER_ID_MAX_LENGTH)
    .replace(/^-+|-+$/g, "");
