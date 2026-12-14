// City settings kept in the browser. Small on purpose: the home page imports
// it, and must not pull in the City itself.

/** "on" or "off": the viewer's own music choice, over the A/B default. */
export const AUDIO_KEY = "tsv2_city_audio";
/** "1": open the City instead of the home page. */
export const DEFAULT_KEY = "tsv2_city_default";
/** Set once the City was shown in this tab, so home redirects only once. */
export const SEEN_KEY = "tsv2_city_seen";

type Where = "local" | "session";

function area(where: Where): Storage {
  return where === "local" ? window.localStorage : window.sessionStorage;
}

export function readPref(where: Where, key: string): string | null {
  try {
    return area(where).getItem(key);
  } catch {
    return null;
  }
}

export function writePref(where: Where, key: string, value: string | null) {
  try {
    if (value === null) area(where).removeItem(key);
    else area(where).setItem(key, value);
  } catch {
    // Private mode: the setting just is not kept.
  }
}
