"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { fmt } from "@/lib/i18n";
import { countdown, dateTime } from "@/lib/time";
import { useNow } from "@/lib/use-now";
import type { Access, Dub, Energy, EpisodeNumber, Stream, Unlock } from "@/lib/types";
import { EnergyGauge } from "./EnergyGauge";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import styles from "./Player.module.css";

type Phase =
  | { kind: "checking" }
  | { kind: "locked"; cost: number }
  | { kind: "broke"; cost: number; energy: Energy }
  | { kind: "early"; until: string }
  | { kind: "vip" }
  | { kind: "playing"; stream: Stream }
  | { kind: "error" };

const PROGRESS_EVERY_MS = 15_000;

export function dubKey(d: Dub): string {
  return d.fandub_slug ?? "original";
}

export function Player({
  slug,
  number,
  dubs,
  episodes,
}: {
  slug: string;
  number: number;
  dubs: Dub[];
  episodes: EpisodeNumber[];
}) {
  const d = useDict();
  const router = useRouter();
  const search = useSearchParams();
  const { me, ensureGuest, setEnergy } = useViewer();
  const dub = dubs.find((x) => dubKey(x) === search.get("dub")) ?? dubs[0];
  // The phase belongs to one episode; a different episode starts as "checking".
  const [state, setState] = useState<{ id: number; phase: Phase }>({ id: 0, phase: { kind: "checking" } });
  const phase: Phase = state.id === dub.episode_id ? state.phase : { kind: "checking" };
  const [busy, setBusy] = useState(false);
  const meReady = me !== null;

  const loadStream = useCallback(async (episodeId: number) => {
    const stream = await api<Stream>(`/episodes/${episodeId}/stream`);
    setState({ id: episodeId, phase: { kind: "playing", stream } });
  }, []);

  // Decide what to show for this episode and dub.
  useEffect(() => {
    if (!meReady) return;
    let alive = true;
    const id = dub.episode_id;
    const set = (p: Phase) => alive && setState({ id, phase: p });
    (async () => {
      await ensureGuest();
      const acc = await api<Access>(`/episodes/${id}/access`);
      if (!alive) return;
      if (acc.state === "open") await loadStream(id);
      else if (acc.state === "early") set({ kind: "early", until: acc.expires_at ?? "" });
      else if (acc.state === "vip_only") set({ kind: "vip" });
      else set({ kind: "locked", cost: acc.cost });
    })().catch(() => set({ kind: "error" }));
    return () => {
      alive = false;
    };
    // ensureGuest changes identity as `me` updates; the check only depends on the episode.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dub.episode_id, meReady, loadStream]);

  /**
   * Unlocks an episode; returns false when short, showing the recharge panel
   * in place of the current episode.
   */
  const currentId = dub.episode_id;
  const unlock = useCallback(
    async (episodeId: number, cost: number): Promise<boolean> => {
      const setPhase = (p: Phase) => setState({ id: currentId, phase: p });
      setBusy(true);
      try {
        const u = await api<Unlock>(`/episodes/${episodeId}/unlock`, { method: "POST" });
        setEnergy(u.energy);
        return true;
      } catch (e) {
        if (e instanceof ApiFailure && e.error.code === "not_enough_energy") {
          const det = e.error.details as { energy: Energy; need: number };
          setEnergy(det.energy);
          setPhase({ kind: "broke", cost: det.need ?? cost, energy: det.energy });
          return false;
        }
        setPhase({ kind: "error" });
        return false;
      } finally {
        setBusy(false);
      }
    },
    [setEnergy, currentId],
  );

  const onUnlock = async (cost: number) => {
    if (await unlock(currentId, cost)) {
      await loadStream(currentId).catch(() => setState({ id: currentId, phase: { kind: "error" } }));
    }
  };

  /** Where the next episode lives (same dub when it exists). */
  const nextHref = useCallback(
    (nextId: number) => {
      const n = episodes.find((e) => e.dubs.some((x) => x.episode_id === nextId));
      if (!n) return null;
      const target = n.dubs.find((x) => x.episode_id === nextId)!;
      return `/anime/${slug}/${n.number}${target === n.dubs[0] ? "" : `?dub=${dubKey(target)}`}`;
    },
    [episodes, slug],
  );

  const setDub = (x: Dub) => {
    const q = new URLSearchParams(search);
    if (x === dubs[0]) q.delete("dub");
    else q.set("dub", dubKey(x));
    router.replace(`/anime/${slug}/${number}${q.size ? `?${q}` : ""}`, { scroll: false });
  };

  return (
    <div className={styles.player}>
      <div className={styles.stage}>
        {phase.kind === "playing" ? (
          <Video
            key={phase.stream.episode_id}
            stream={phase.stream}
            canSaveProgress={!!me?.user}
            nextHref={phase.stream.next_episode_id ? nextHref(phase.stream.next_episode_id) : null}
            unlockNext={unlock}
          />
        ) : (
          <Gate phase={phase} number={number} busy={busy} onUnlock={onUnlock} />
        )}
      </div>
      {dubs.length > 1 && (
        <div className={styles.dubs} role="group" aria-label={d.anime.dub}>
          <span>{d.anime.dub}</span>
          {dubs.map((x) => (
            <button
              key={x.episode_id}
              type="button"
              className={styles.dub}
              aria-pressed={x === dub}
              onClick={() => setDub(x)}
            >
              {x.fandub_name ?? d.anime.original}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** Everything shown instead of the video: checking, locked, recharge, VIP. */
function Gate({
  phase,
  number,
  busy,
  onUnlock,
}: {
  phase: Exclude<Phase, { kind: "playing" }>;
  number: number;
  busy: boolean;
  onUnlock: (cost: number) => void;
}) {
  const d = useDict();
  const { me } = useViewer();
  const now = useNow();
  const energy = me?.energy;

  if (phase.kind === "checking") {
    return (
      <div className={styles.gate} role="status">
        <span className={styles.spinner} aria-hidden />
        <span className="sr-only">{d.player.loading}</span>
      </div>
    );
  }
  if (phase.kind === "error") {
    return (
      <div className={styles.gate} role="alert">
        <p>{d.player.failed}</p>
      </div>
    );
  }
  if (phase.kind === "early") {
    return (
      <div className={`${styles.gate} ${styles.vipGate}`}>
        <p className={styles.gateTitle}>{d.anime.early}</p>
        <p>{fmt(d.player.early, { t: phase.until ? dateTime(phase.until, d.locale) : "" })}</p>
      </div>
    );
  }
  if (phase.kind === "vip") {
    return (
      <div className={`${styles.gate} ${styles.vipGate}`}>
        <p className={styles.gateTitle}>{d.anime.vipOnly}</p>
        <p>{d.player.vipOnly}</p>
      </div>
    );
  }

  const cost = phase.cost;
  const shown = phase.kind === "broke" ? phase.energy : energy;
  const enough = !!shown && (shown.unlimited || shown.current >= cost);
  return (
    <div className={styles.gate}>
      <p className={styles.gateTitle}>{enough ? fmt(d.player.unlockTitle, { n: number }) : d.player.notEnough}</p>
      {shown && <EnergyGauge energy={shown} preview={enough ? cost : 0} size="lg" />}
      {enough ? (
        <>
          <p className={styles.gateText}>{d.player.unlockBody}</p>
          <button type="button" className="btn btn-energy" disabled={busy} onClick={() => onUnlock(cost)}>
            {fmt(d.player.unlock, { cost })}
          </button>
        </>
      ) : (
        <>
          {shown?.next_at && shown.full_at && (
            <p className={styles.gateText}>
              {fmt(d.player.rechargeBody, { t: countdown(shown.next_at, now), full: countdown(shown.full_at, now) })}
            </p>
          )}
          {!me?.user && (
            <>
              <p className={styles.gateText}>{d.player.rechargeGuest}</p>
              <LoginButton />
            </>
          )}
        </>
      )}
    </div>
  );
}

function Video({
  stream,
  canSaveProgress,
  nextHref,
  unlockNext,
}: {
  stream: Stream;
  canSaveProgress: boolean;
  nextHref: string | null;
  unlockNext: (episodeId: number, cost: number) => Promise<boolean>;
}) {
  const d = useDict();
  const router = useRouter();
  const ref = useRef<HTMLVideoElement>(null);
  const lastSent = useRef(0);
  const [time, setTime] = useState(0);
  const [failed, setFailed] = useState(false);
  const [confirmNext, setConfirmNext] = useState<number | null>(null);

  // Attach the HLS stream (native on Safari, hls.js elsewhere).
  useEffect(() => {
    const video = ref.current;
    if (!video) return;
    let destroy = () => {};
    const resume = () => {
      const p = stream.position_seconds;
      const dur = stream.duration_seconds || video.duration;
      if (p > 10 && (!dur || p < dur - 30)) video.currentTime = p;
    };
    video.addEventListener("loadedmetadata", resume, { once: true });
    if (video.canPlayType("application/vnd.apple.mpegurl")) {
      video.src = stream.hls_url;
    } else {
      import("hls.js").then(({ default: Hls }) => {
        if (!Hls.isSupported()) {
          setFailed(true);
          return;
        }
        const hls = new Hls({ capLevelToPlayerSize: true });
        hls.on(Hls.Events.ERROR, (_, data) => data.fatal && setFailed(true));
        hls.loadSource(stream.hls_url);
        hls.attachMedia(video);
        destroy = () => hls.destroy();
      });
    }
    return () => {
      video.removeEventListener("loadedmetadata", resume);
      destroy();
    };
  }, [stream]);

  const report = useCallback(
    (force = false) => {
      const video = ref.current;
      if (!canSaveProgress || !video || !video.duration) return;
      const nowMs = Date.now();
      if (!force && nowMs - lastSent.current < PROGRESS_EVERY_MS) return;
      lastSent.current = nowMs;
      api("/watch/progress", {
        method: "POST",
        body: {
          episode_id: stream.episode_id,
          position_seconds: Math.floor(video.currentTime),
          duration_seconds: Math.floor(video.duration),
        },
      }).catch(() => undefined);
    },
    [canSaveProgress, stream.episode_id],
  );

  useEffect(() => {
    const flush = () => document.visibilityState === "hidden" && report(true);
    document.addEventListener("visibilitychange", flush);
    return () => document.removeEventListener("visibilitychange", flush);
  }, [report]);

  const goNext = async () => {
    const nextId = stream.next_episode_id;
    if (!nextId || !nextHref) return;
    const acc = await api<Access>(`/episodes/${nextId}/access`).catch(() => null);
    if (acc?.state === "open" || acc?.state === "early" || acc?.state === "vip_only" || !acc) {
      router.push(nextHref);
    } else {
      setConfirmNext(acc.cost);
    }
  };

  const confirm = async () => {
    const nextId = stream.next_episode_id;
    if (!nextId || !nextHref || confirmNext === null) return;
    const ok = await unlockNext(nextId, confirmNext);
    setConfirmNext(null);
    if (ok) router.push(nextHref);
  };

  const inOp = stream.op_start !== null && stream.op_end !== null && time >= stream.op_start && time < stream.op_end;
  const atEnd = stream.ed_start !== null && time >= stream.ed_start;

  if (failed) {
    return (
      <div className={styles.gate} role="alert">
        <p>{d.player.failed}</p>
      </div>
    );
  }
  return (
    <>
      <video
        ref={ref}
        className={styles.video}
        controls
        autoPlay
        playsInline
        onTimeUpdate={(e) => {
          setTime(e.currentTarget.currentTime);
          report();
        }}
        onPause={() => report(true)}
        onEnded={() => {
          report(true);
          goNext();
        }}
      />
      <div className={styles.overlay}>
        {inOp && (
          <button
            type="button"
            className="btn btn-quiet"
            onClick={() => ref.current && (ref.current.currentTime = stream.op_end!)}
          >
            {d.player.skipOp}
          </button>
        )}
        {atEnd && nextHref && confirmNext === null && (
          <button type="button" className="btn" onClick={goNext}>
            {d.player.nextEp}
          </button>
        )}
      </div>
      {confirmNext !== null && (
        <div className={styles.confirm} role="dialog" aria-modal="false" aria-labelledby="next-confirm">
          <p id="next-confirm">{fmt(d.player.autoplay, { cost: confirmNext })}</p>
          <div className={styles.confirmButtons}>
            <button type="button" className="btn btn-energy" onClick={confirm}>
              {d.player.confirm}
            </button>
            <button type="button" className="btn btn-quiet" onClick={() => setConfirmNext(null)}>
              {d.player.cancel}
            </button>
          </div>
        </div>
      )}
    </>
  );
}
