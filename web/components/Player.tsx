"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { attachStream } from "@/lib/hls";
import { SEEK_EVENT, TIME_EVENT } from "@/lib/player-events";
import { fmt } from "@/lib/i18n";
import { countdown, dateTime } from "@/lib/time";
import { useNow } from "@/lib/use-now";
import type { Access, Dub, Energy, EpisodeNumber, Rewards, Stream, Unlock } from "@/lib/types";
import { EnergyGauge } from "./EnergyGauge";
import { LoginButton } from "./Hud";
import { Recharge } from "./Recharge";
import { useDict, useViewer } from "./providers";
import styles from "./Player.module.css";

type Phase =
  | { kind: "checking" }
  | { kind: "locked"; cost: number }
  | { kind: "broke"; cost: number; energy: Energy }
  | { kind: "early"; until: string; crystals: number }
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
  const { me, ensureGuest, setEnergy, setWallet } = useViewer();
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
      else if (acc.state === "early") set({ kind: "early", until: acc.expires_at ?? "", crystals: acc.crystals ?? 0 });
      else if (acc.state === "vip_only") set({ kind: "vip" });
      else if (acc.cost === 0) {
        // Premium/VIP: free, no question asked.
        await api<Unlock>(`/episodes/${id}/unlock`, { method: "POST" });
        if (alive) await loadStream(id);
      } else set({ kind: "locked", cost: acc.cost });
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
  const [crystalNote, setCrystalNote] = useState(false);
  const [chargedFor, setChargedFor] = useState(0);
  const wallet = me?.wallet;
  const unlock = useCallback(
    async (episodeId: number, cost: number, pay?: "crystal"): Promise<boolean> => {
      const setPhase = (p: Phase) => setState({ id: currentId, phase: p });
      setBusy(true);
      setCrystalNote(false);
      try {
        const u = await api<Unlock>(`/episodes/${episodeId}/unlock`, {
          method: "POST",
          body: pay ? { pay } : undefined,
        });
        setEnergy(u.energy);
        if (u.crystals !== undefined && wallet) setWallet({ ...wallet, crystals: u.crystals });
        return true;
      } catch (e) {
        if (e instanceof ApiFailure && e.error.code === "not_enough_crystals") {
          setCrystalNote(true);
          return false;
        }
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
    [setEnergy, setWallet, wallet, currentId],
  );

  const onUnlock = async (cost: number, pay?: "crystal") => {
    if (await unlock(currentId, cost, pay)) {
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

  // The recharge panel shows whenever this episode costs more energy than the viewer has:
  // after a failed unlock, or straight away when the episode opens.
  // After a top-up it stays open for this episode, so a sponsor clip's confirmation is not cut off.
  const liveEnergy = me?.energy;
  const lockedCost = phase.kind === "broke" || phase.kind === "locked" ? phase.cost : 0;
  const short =
    phase.kind === "broke" ||
    (phase.kind === "locked" && !!liveEnergy && !liveEnergy.unlimited && liveEnergy.current < phase.cost);
  const showRecharge = lockedCost > 0 && (short || chargedFor === currentId);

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
          <Gate phase={phase} number={number} busy={busy} crystalNote={crystalNote} onUnlock={onUnlock} />
        )}
      </div>
      {showRecharge && (
        <section className={`panel ${styles.recharge}`} aria-labelledby="recharge-title">
          <h2 id="recharge-title">{d.recharge.title}</h2>
          <Recharge
            onCharged={(e) => {
              setChargedFor(currentId);
              if (e.current >= lockedCost) setState({ id: currentId, phase: { kind: "locked", cost: lockedCost } });
            }}
          />
        </section>
      )}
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
  crystalNote,
  onUnlock,
}: {
  phase: Exclude<Phase, { kind: "playing" }>;
  number: number;
  busy: boolean;
  crystalNote: boolean;
  onUnlock: (cost: number, pay?: "crystal") => void;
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
    const crystals = me?.wallet?.crystals ?? 0;
    return (
      <div className={`${styles.gate} ${styles.vipGate}`}>
        <p className={styles.gateTitle}>{d.anime.early}</p>
        <p className={styles.gateText}>
          {fmt(d.player.early, { t: phase.until ? dateTime(phase.until, d.locale) : "" })}
        </p>
        <div className={styles.gateActions}>
          {me?.user && phase.crystals > 0 && (
            <button type="button" className="btn btn-crystal" disabled={busy} onClick={() => onUnlock(0, "crystal")}>
              {fmt(d.player.earlyUnlock, { c: phase.crystals })}
            </button>
          )}
          <Link href="/premium" className="btn btn-vip">
            {d.player.getVip}
          </Link>
        </div>
        {me?.user && crystalNote && (
          <p className={styles.gateText} role="alert">
            {fmt(d.shop.notEnough, { need: phase.crystals, have: crystals })}{" "}
            <Link href="/premium#crystals" className={styles.inlineLink}>
              {d.recharge.buyCrystals}
            </Link>
          </p>
        )}
        {me && !me.user && (
          <>
            <p className={styles.gateText}>{d.player.earlyLogin}</p>
            <LoginButton />
          </>
        )}
      </div>
    );
  }
  if (phase.kind === "vip") {
    return (
      <div className={`${styles.gate} ${styles.vipGate}`}>
        <p className={styles.gateTitle}>{d.anime.vipOnly}</p>
        <p className={styles.gateText}>{d.player.vipOnly}</p>
        <Link href="/premium" className="btn btn-vip">
          {d.player.getVip}
        </Link>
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
  const { celebrate } = useViewer();
  const ref = useRef<HTMLVideoElement>(null);
  const lastSent = useRef(0);
  const [time, setTime] = useState(0);
  const [failed, setFailed] = useState(false);
  const [confirmNext, setConfirmNext] = useState<number | null>(null);

  // Attach the HLS stream (native on Safari, hls.js elsewhere).
  useEffect(() => {
    const video = ref.current;
    if (!video) return;
    const resume = () => {
      const p = stream.position_seconds;
      const dur = stream.duration_seconds || video.duration;
      if (p > 10 && (!dur || p < dur - 30)) video.currentTime = p;
    };
    video.addEventListener("loadedmetadata", resume, { once: true });
    const detach = attachStream(video, stream.hls_url, () => setFailed(true));
    return () => {
      video.removeEventListener("loadedmetadata", resume);
      detach();
    };
  }, [stream]);

  const report = useCallback(
    (force = false) => {
      const video = ref.current;
      if (!canSaveProgress || !video || !video.duration) return;
      const nowMs = Date.now();
      if (!force && nowMs - lastSent.current < PROGRESS_EVERY_MS) return;
      lastSent.current = nowMs;
      api<{ newly_completed: boolean; rewards?: Rewards }>("/watch/progress", {
        method: "POST",
        body: {
          episode_id: stream.episode_id,
          position_seconds: Math.floor(video.currentTime),
          duration_seconds: Math.floor(video.duration),
        },
      })
        .then((p) => p.newly_completed && celebrate(p.rewards))
        .catch(() => undefined);
    },
    [canSaveProgress, stream.episode_id, celebrate],
  );

  useEffect(() => {
    const flush = () => document.visibilityState === "hidden" && report(true);
    document.addEventListener("visibilitychange", flush);
    return () => document.removeEventListener("visibilitychange", flush);
  }, [report]);

  // Comments talk to the player through window events: a timestamp link seeks,
  // and the comment form asks for the current time.
  useEffect(() => {
    const seek = (e: Event) => {
      const video = ref.current;
      const t = (e as CustomEvent<number>).detail;
      if (!video || typeof t !== "number") return;
      video.currentTime = t;
      video.scrollIntoView({ behavior: "smooth", block: "center" });
      void video.play().catch(() => undefined);
    };
    const ask = (e: Event) => {
      const video = ref.current;
      if (video) (e as CustomEvent<{ set: (t: number) => void }>).detail.set(Math.floor(video.currentTime));
    };
    window.addEventListener(SEEK_EVENT, seek);
    window.addEventListener(TIME_EVENT, ask);
    return () => {
      window.removeEventListener(SEEK_EVENT, seek);
      window.removeEventListener(TIME_EVENT, ask);
    };
  }, []);

  const goNext = async () => {
    const nextId = stream.next_episode_id;
    if (!nextId || !nextHref) return;
    const acc = await api<Access>(`/episodes/${nextId}/access`).catch(() => null);
    if (acc?.state === "open" || acc?.state === "early" || acc?.state === "vip_only" || !acc) {
      router.push(nextHref);
    } else if (acc.cost === 0) {
      // Subscribers: free, so no confirmation (the watch page unlocks it).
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
