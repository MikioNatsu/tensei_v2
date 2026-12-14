"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { api } from "@/lib/client";
import { fmt } from "@/lib/i18n";
import { useNow } from "@/lib/use-now";
import type { EpisodeNumber } from "@/lib/types";
import { useDict, useViewer } from "./providers";
import styles from "./EpisodeGrid.module.css";

/** Episode tiles with the viewer's state: open, VIP-early, VIP-only or locked. */
export function EpisodeGrid({
  animeId,
  slug,
  vipOnly,
  episodes,
  current,
}: {
  animeId: number;
  slug: string;
  vipOnly: boolean;
  episodes: EpisodeNumber[];
  current?: number;
}) {
  const d = useDict();
  const { me } = useViewer();
  const now = useNow(60_000);
  const [open, setOpen] = useState<Set<number>>(new Set());
  const viewerKey = me ? `${me.user?.id ?? "g"}:${me.energy?.current ?? ""}` : "";

  useEffect(() => {
    if (!viewerKey) return;
    let alive = true;
    api<{ items: { number: number }[] }>(`/anime/${animeId}/unlocks`)
      .then((r) => alive && setOpen(new Set(r.items.map((i) => i.number))))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [animeId, viewerKey]);

  if (episodes.length === 0) return <p className={styles.empty}>{d.anime.noEpisodes}</p>;
  return (
    <ol className={styles.grid}>
      {episodes.map((e) => {
        const isVip = me?.tier === "vip";
        const early = !isVip && e.early_until !== null && new Date(e.early_until).getTime() > now;
        const state = vipOnly && !isVip ? "vip" : open.has(e.number) ? "open" : early ? "early" : "locked";
        const lockedNote = me?.energy?.unlimited ? "∞" : "⚡";
        const note = { vip: d.anime.vipOnly, early: d.anime.early, open: d.anime.open, locked: lockedNote }[state];
        return (
          <li key={e.number}>
            <Link
              href={`/anime/${slug}/${e.number}`}
              className={`${styles.tile} ${styles[state]} ${current === e.number ? styles.current : ""}`}
              aria-current={current === e.number ? "page" : undefined}
            >
              <span className={styles.num}>{e.number}</span>
              <span className={styles.label}>
                <span className="sr-only">{fmt(d.anime.episode, { n: e.number })}. </span>
                {note}
              </span>
            </Link>
          </li>
        );
      })}
    </ol>
  );
}
