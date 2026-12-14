import { fmt, num } from "@/lib/i18n";
import type { Dict } from "@/lib/i18n";
import type { Reward } from "@/lib/types";
import styles from "./RewardChips.module.css";

/** A reward bundle as small coloured chips, one per currency. */
export function RewardChips({ reward, d, label }: { reward: Reward; d: Dict; label?: string }) {
  const chips: { key: string; text: string; cls: string }[] = [];
  if (reward.neon) chips.push({ key: "neon", text: `${num(reward.neon)} ${d.game.neon}`, cls: styles.neon });
  if (reward.energy) chips.push({ key: "energy", text: `+${reward.energy} ⚡`, cls: styles.energy });
  if (reward.xp) chips.push({ key: "xp", text: `${num(reward.xp)} XP`, cls: styles.xp });
  if (reward.crystals) chips.push({ key: "crystals", text: `${num(reward.crystals)} 💎`, cls: styles.crystal });
  if (reward.shards)
    chips.push({ key: "shards", text: fmt(d.game.shardsN, { n: reward.shards }), cls: styles.crystal });
  return (
    <ul className={styles.chips} aria-label={label ?? d.game.rewards}>
      {chips.map((c) => (
        <li key={c.key} className={c.cls}>
          {c.text}
        </li>
      ))}
    </ul>
  );
}
