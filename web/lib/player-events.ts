// Window events between the episode comments and the player.

/** detail: seconds to seek to. */
export const SEEK_EVENT = "tensei:seek";
/** detail: { set(seconds) }; the player answers with its current time. */
export const TIME_EVENT = "tensei:time";

export function seekPlayer(seconds: number) {
  window.dispatchEvent(new CustomEvent(SEEK_EVENT, { detail: seconds }));
}

/** The player's current time, or null when no player answers. */
export function playerTime(): number | null {
  let t: number | null = null;
  window.dispatchEvent(new CustomEvent(TIME_EVENT, { detail: { set: (s: number) => (t = s) } }));
  return t;
}
