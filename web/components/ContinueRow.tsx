"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/client";
import { fmt, title } from "@/lib/i18n";
import type { ContinueItem } from "@/lib/types";
import { PosterCard, Row } from "./Poster";
import { useDict, useViewer } from "./providers";

/** Signed-in users' recently watched anime, newest first. */
export function ContinueRow() {
  const d = useDict();
  const { me } = useViewer();
  const userId = me?.user?.id;
  const [items, setItems] = useState<ContinueItem[]>([]);

  useEffect(() => {
    if (!userId) return;
    let alive = true;
    api<{ items: ContinueItem[] }>("/me/continue")
      .then((r) => alive && setItems(r.items))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [userId]);

  if (!userId || items.length === 0) return null;
  return (
    <Row title={d.home.continue}>
      {items.map((c) => (
        <PosterCard
          key={c.anime_id}
          href={`/anime/${c.slug}/${c.number}`}
          id={c.anime_id}
          posterUrl={c.poster_url}
          title={title(c, d.lang)}
          badge={fmt(d.home.episodeShort, { n: c.number })}
          sub={c.duration_seconds > 0 ? `${Math.round((100 * c.position_seconds) / c.duration_seconds)}%` : undefined}
        />
      ))}
    </Row>
  );
}
