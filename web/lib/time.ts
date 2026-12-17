// Time helpers. Dates shown to people are in Tashkent time (UTC+5).

const TZ = "Asia/Tashkent";

/** h:mm:ss or m:ss until `to`, never negative. */
export function countdown(to: string | Date, now: number): string {
  const s = Math.max(0, Math.ceil((new Date(to).getTime() - now) / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  const mm = h > 0 ? String(m).padStart(2, "0") : String(m);
  return `${h > 0 ? h + ":" : ""}${mm}:${String(sec).padStart(2, "0")}`;
}

/** "14 dek., 21:30" style date and time in Tashkent. */
export function dateTime(v: string | Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, {
    timeZone: TZ,
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  }).format(new Date(v));
}

/** Seconds as m:ss or h:mm:ss (video positions). */
export function clock(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  return `${h > 0 ? h + ":" + String(m).padStart(2, "0") : m}:${String(s % 60).padStart(2, "0")}`;
}

/** "14 dekabr 2026" style date in Tashkent. */
export function dateLong(v: string | Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { timeZone: TZ, day: "numeric", month: "long", year: "numeric" }).format(new Date(v));
}

/** "21:30" in Tashkent. */
export function timeOnly(v: string | Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { timeZone: TZ, hour: "2-digit", minute: "2-digit" }).format(new Date(v));
}

/** A Tashkent YYYY-MM-DD as a weekday and date ("Juma, 18 dekabr"). */
export function dayLabel(day: string, locale: string): string {
  // Noon UTC on that date is the same calendar day in Tashkent.
  const d = new Date(day + "T12:00:00Z");
  return new Intl.DateTimeFormat(locale, { timeZone: TZ, weekday: "long", day: "numeric", month: "long" }).format(d);
}
