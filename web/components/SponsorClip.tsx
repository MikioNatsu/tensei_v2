"use client";

import { useEffect, useRef, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { attachStream } from "@/lib/hls";
import { fmt } from "@/lib/i18n";
import { countdown } from "@/lib/time";
import { useNow } from "@/lib/use-now";
import type { Energy, SponsorFinish, SponsorStart } from "@/lib/types";
import { useDict, useViewer } from "./providers";
import styles from "./SponsorClip.module.css";

type State =
  | { kind: "starting" }
  | { kind: "watching"; s: SponsorStart; until: number }
  | { kind: "claiming"; s: SponsorStart }
  | { kind: "done"; added: number }
  | { kind: "error"; message: string };

/**
 * A rewarded sponsor clip in a modal: the server starts a timer, the viewer
 * watches, then claims the energy once the clip has run its length.
 */
export function SponsorClip({
  onClose,
  onEnergy,
}: {
  onClose: () => void;
  onEnergy: (e: Energy, added: number) => void;
}) {
  const d = useDict();
  const { ensureGuest } = useViewer();
  const dialog = useRef<HTMLDialogElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const [state, setState] = useState<State>({ kind: "starting" });
  const now = useNow(250);

  useEffect(() => {
    dialog.current?.showModal();
    let alive = true;
    (async () => {
      await ensureGuest();
      const s = await api<SponsorStart>("/sponsor/start", { method: "POST" });
      if (alive) setState({ kind: "watching", s, until: Date.now() + s.watch_seconds * 1000 });
    })().catch((e) => {
      if (!alive) return;
      const code = e instanceof ApiFailure ? e.error.code : "";
      const message =
        code === "sponsor_limit"
          ? d.sponsor.limit
          : code === "no_clip"
            ? d.sponsor.none
            : code === "energy_full"
              ? d.sponsor.full
              : d.sponsor.failed;
      setState({ kind: "error", message });
    });
    return () => {
      alive = false;
    };
    // Starts one clip per mount.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const clipUrl = state.kind === "watching" ? state.s.clip.video_url : null;
  useEffect(() => {
    const v = video.current;
    if (!v || !clipUrl) return;
    const detach = attachStream(v, clipUrl, () => setState({ kind: "error", message: d.sponsor.failed }));
    v.play().catch(() => undefined);
    return detach;
  }, [clipUrl, d.sponsor.failed]);

  const claim = async (s: SponsorStart) => {
    setState({ kind: "claiming", s });
    try {
      const f = await api<SponsorFinish>("/sponsor/finish", { method: "POST", body: { token: s.token } });
      onEnergy(f.energy, f.added);
      setState({ kind: "done", added: f.added });
    } catch (e) {
      const wait = e instanceof ApiFailure && e.error.code === "too_early";
      if (wait) {
        const secs = (e.error.details as { wait_seconds?: number })?.wait_seconds ?? 2;
        setState({ kind: "watching", s, until: Date.now() + secs * 1000 });
      } else {
        setState({ kind: "error", message: d.sponsor.failed });
      }
    }
  };

  const visit = async (token: string) => {
    // Open the tab synchronously (popup blockers), then point it at the link.
    const tab = window.open("", "_blank");
    try {
      const { link_url } = await api<{ link_url: string }>("/sponsor/click", { method: "POST", body: { token } });
      if (tab && link_url) {
        tab.opener = null;
        tab.location.href = link_url;
      } else tab?.close();
    } catch {
      tab?.close();
    }
  };

  const s = state.kind === "watching" || state.kind === "claiming" ? state.s : null;
  const ready = state.kind === "watching" && now >= state.until;
  return (
    <dialog
      ref={dialog}
      className={`panel ${styles.dialog}`}
      onClose={onClose}
      onCancel={(e) => state.kind === "claiming" && e.preventDefault()}
      aria-labelledby="sponsor-title"
    >
      <h2 id="sponsor-title">{s ? s.clip.title : d.sponsor.title}</h2>
      <div className={styles.screen}>
        {s && <video ref={video} className={styles.video} playsInline autoPlay controls={false} />}
        {state.kind === "starting" && <span className={styles.spinner} aria-hidden />}
        {state.kind === "done" && <p className={styles.reward}>{fmt(d.sponsor.done, { n: state.added })}</p>}
        {state.kind === "error" && (
          <p className={styles.message} role="alert">
            {state.message}
          </p>
        )}
      </div>
      <div className={styles.actions}>
        {state.kind === "watching" && !ready && (
          <p className={styles.timer} role="timer">
            {fmt(d.sponsor.watch, { t: countdown(new Date(state.until), now) })}
          </p>
        )}
        {s && (
          <button type="button" className="btn btn-energy" disabled={!ready} onClick={() => claim(s)}>
            {fmt(d.sponsor.claim, { n: s.reward })}
          </button>
        )}
        {s?.clip.has_link && (
          <button type="button" className="btn btn-quiet" onClick={() => visit(s.token)}>
            {d.sponsor.visit}
          </button>
        )}
        {(state.kind === "done" || state.kind === "error") && (
          <button type="button" className="btn" onClick={() => dialog.current?.close()}>
            {d.player.close}
          </button>
        )}
      </div>
    </dialog>
  );
}
