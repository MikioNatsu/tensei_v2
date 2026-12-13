"use client";

import { fmt } from "@/lib/i18n";
import { countdown } from "@/lib/time";
import { useNow } from "@/lib/use-now";
import type { Energy } from "@/lib/types";
import { useDict } from "./providers";
import styles from "./EnergyGauge.module.css";

/**
 * Energy as segmented cells, one per point. `preview` highlights the cells an
 * action would spend.
 */
export function EnergyGauge({
  energy,
  preview = 0,
  size = "md",
}: {
  energy: Energy;
  preview?: number;
  size?: "md" | "lg";
}) {
  const d = useDict();
  const now = useNow();
  const label = `${d.energy.label}: ${energy.unlimited ? d.energy.unlimited : `${energy.current}/${energy.max}`}`;
  if (energy.unlimited) {
    return (
      <span className={`${styles.gauge} ${styles[size]}`} aria-label={label}>
        <span className={styles.bar}>
          <span className={styles.bolt} aria-hidden>
            ⚡
          </span>
          <span className={styles.num}>∞</span>
        </span>
      </span>
    );
  }
  const cells = Math.min(Math.max(energy.max, energy.current), 16);
  const spendFrom = energy.current - preview;
  return (
    <span className={`${styles.gauge} ${styles[size]}`} role="img" aria-label={label}>
      <span className={styles.bar}>
        <span className={styles.bolt} aria-hidden>
          ⚡
        </span>
        <span className={styles.cells} aria-hidden>
          {Array.from({ length: cells }, (_, i) => {
            const filled = i < energy.current;
            const cls = [
              styles.cell,
              filled ? styles.on : "",
              filled && i >= spendFrom ? styles.spend : "",
              i >= energy.max ? styles.over : "",
              !filled && i === energy.current ? styles.charging : "",
            ].join(" ");
            return <span key={i} className={cls} />;
          })}
        </span>
        <span className={styles.num}>
          {energy.current}
          <span className={styles.max}>/{energy.max}</span>
        </span>
      </span>
      {energy.next_at && (
        <span className={styles.next}>{fmt(d.energy.next, { t: countdown(energy.next_at, now) })}</span>
      )}
    </span>
  );
}
