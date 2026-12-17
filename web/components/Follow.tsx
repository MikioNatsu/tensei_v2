"use client";
// Follow buttons and the 1-10 rating. The pages around them are cached for
// every viewer, so the viewer's own state is loaded here, in the browser.
import { useEffect, useState } from "react";
import { api } from "@/lib/client";
import { fmt, num } from "@/lib/i18n";
import type { AnimeState, Followed, MyFollows, Rated, Rating, Rewards } from "@/lib/types";
import { useDict, useViewer } from "./providers";
import styles from "./Follow.module.css";

const SCORES = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10];

function questRewards(f: Followed): Rewards | null {
  return f.quests?.length ? { xp: 0, neon: 0, energy: 0, crystals: 0, shards: 0, quests: f.quests } : null;
}

/** Follow a studio, with its follower count. */
export function StudioFollow({ id, followers }: { id: number; followers: number }) {
  const d = useDict();
  const { me, celebrate, toast } = useViewer();
  const signedIn = !!me?.user;
  const [following, setFollowing] = useState(false);
  const [count, setCount] = useState(followers);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!signedIn) return;
    let live = true;
    api<MyFollows>("/me/follows")
      .then((f) => live && setFollowing(f.studios.some((s) => s.id === id)))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [signedIn, id]);

  async function toggle() {
    if (!signedIn) {
      toast(d.studios.login);
      return;
    }
    setBusy(true);
    try {
      const res = await api<Followed>(`/follow/studio/${id}`, { method: following ? "DELETE" : "POST" });
      setFollowing(res.following);
      setCount(res.followers);
      celebrate(questRewards(res));
    } catch {
      toast(d.studios.failed);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className={styles.follow}>
      <button
        type="button"
        className={following ? "btn btn-quiet" : "btn"}
        aria-pressed={following}
        disabled={busy}
        onClick={toggle}
      >
        {following ? d.studios.following : d.studios.follow}
      </button>
      <span className={styles.count}>{fmt(d.studios.followers, { n: num(count) })}</span>
    </div>
  );
}

/** Follow an anime and give it a score. */
export function AnimeActions({ animeId, rating }: { animeId: number; rating: Rating }) {
  const d = useDict();
  const { me, celebrate, toast } = useViewer();
  const signedIn = !!me?.user;
  const [state, setState] = useState<AnimeState>({ following: false, score: null });
  const [site, setSite] = useState(rating);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!signedIn) return;
    let live = true;
    api<AnimeState>(`/me/anime/${animeId}`)
      .then((s) => live && setState(s))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [signedIn, animeId]);

  async function toggleFollow() {
    if (!signedIn) {
      toast(d.anime.login);
      return;
    }
    setBusy(true);
    try {
      const res = await api<Followed>(`/follow/anime/${animeId}`, { method: state.following ? "DELETE" : "POST" });
      setState((s) => ({ ...s, following: res.following }));
      if (res.following) toast(d.anime.followHint);
    } catch {
      toast(d.anime.failed);
    } finally {
      setBusy(false);
    }
  }

  async function rate(score: number) {
    if (!signedIn) {
      toast(d.anime.login);
      return;
    }
    setBusy(true);
    try {
      const res = await api<Rated>("/rate", { method: "POST", body: { anime_id: animeId, score } });
      setState((s) => ({ ...s, score: res.score }));
      setSite(res.rating);
      celebrate(res.rewards);
    } catch {
      toast(d.anime.failed);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className={styles.actions}>
      <button
        type="button"
        className="btn btn-quiet"
        aria-pressed={state.following}
        disabled={busy}
        onClick={toggleFollow}
      >
        {state.following ? `✓ ${d.anime.following}` : d.anime.follow}
      </button>
      <div className={styles.rate}>
        <span className={styles.label} id={`rate-${animeId}`}>
          {state.score ? fmt(d.anime.yourScore, { n: state.score }) : d.anime.rate}
        </span>
        <div className={styles.scores} role="group" aria-labelledby={`rate-${animeId}`}>
          {SCORES.map((n) => (
            <button
              key={n}
              type="button"
              className={styles.score}
              data-on={state.score !== null && n <= state.score ? "" : undefined}
              aria-label={fmt(d.anime.rateAria, { n })}
              aria-pressed={state.score === n}
              disabled={busy}
              onClick={() => rate(n)}
            >
              {n}
            </button>
          ))}
        </div>
        <span className={styles.count}>
          {site.count > 0
            ? fmt(d.anime.siteRating, { avg: site.avg.toFixed(1), n: num(site.count) })
            : d.anime.noRatings}
        </span>
      </div>
    </div>
  );
}
