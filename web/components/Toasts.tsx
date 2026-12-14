"use client";

import { fmt, num } from "@/lib/i18n";
import type { Dict } from "@/lib/i18n";
import type { Lang, Rewards } from "@/lib/types";
import styles from "./Toasts.module.css";

/** Most toasts on screen at once. */
export const MAX_TOASTS = 6;

export type Tone = "xp" | "neon" | "energy" | "crystal" | "level" | "quest" | "info";
export type ToastItem = { id: number; text: string; tone: Tone };

/** The stack of reward popups in the corner; announced politely. */
export function Toasts({ items, onDismiss }: { items: ToastItem[]; onDismiss: (id: number) => void }) {
  return (
    <div className={styles.stack} role="status" aria-live="polite">
      {items.map((t) => (
        <button
          key={t.id}
          type="button"
          className={`${styles.toast} ${styles[t.tone]}`}
          onClick={() => onDismiss(t.id)}
        >
          {t.text}
        </button>
      ))}
    </div>
  );
}

/** Turns what an action paid into toasts, biggest news first. */
export function rewardToasts(r: Rewards, d: Dict, lang: Lang): Omit<ToastItem, "id">[] {
  const out: Omit<ToastItem, "id">[] = [];
  if (r.level_up) {
    out.push({ text: fmt(d.game.levelUp, { n: r.level_up.to }), tone: "level" });
    if (r.level_up.rank_up) out.push({ text: fmt(d.game.rankUp, { r: r.level_up.rank }), tone: "level" });
    const items = r.level_up.items?.length ?? 0;
    if (items > 0) out.push({ text: fmt(d.avatar.newItems, { n: items }), tone: "level" });
  }
  if (r.anime_finished) out.push({ text: d.game.animeFinished, tone: "level" });
  if (r.xp > 0) out.push({ text: `+${num(r.xp)} XP`, tone: "xp" });
  const neon = r.neon + (r.level_up?.neon ?? 0);
  if (neon > 0) out.push({ text: `+${num(neon)} ${d.game.neon}`, tone: "neon" });
  const energy = r.energy + (r.level_up?.energy ?? 0);
  if (energy > 0) out.push({ text: `+${energy} ⚡`, tone: "energy" });
  if (r.crystals > 0) out.push({ text: `+${num(r.crystals)} 💎`, tone: "crystal" });
  if (r.shards > 0) out.push({ text: "+" + fmt(d.game.shardsN, { n: r.shards }), tone: "crystal" });
  if (r.neon_capped && r.neon === 0) out.push({ text: d.game.neonCapped, tone: "info" });
  // Every finished quest, but only the first two that merely moved: one
  // episode can nudge half a dozen quests.
  const quests = r.quests ?? [];
  const title = (q: (typeof quests)[number]) => (lang === "ru" ? q.title_ru : q.title_uz);
  for (const q of quests.filter((q) => q.done)) {
    out.push({ text: fmt(d.game.questDone, { t: title(q) }), tone: "quest" });
  }
  for (const q of quests.filter((q) => !q.done).slice(0, 2)) {
    out.push({ text: fmt(d.game.questStep, { t: title(q), p: q.progress, g: q.goal }), tone: "info" });
  }
  return out.slice(0, MAX_TOASTS);
}
