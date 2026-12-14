"use client";
// The City page: picks the PixiJS street or the static hub, loads who is in
// town, records visits and the session length, and draws the controls that
// sit over the canvas. The street itself lives in scene.ts and is imported
// only here, so fast-mode pages never load PixiJS.

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";
import { api } from "@/lib/client";
import { fmt, type Dict } from "@/lib/i18n";
import { GUEST_LOADOUT, lookOf } from "@/lib/items";
import type { Item, Look, Rewards } from "@/lib/types";
import { Avatar } from "../Avatar";
import { useDict, useViewer } from "../providers";
import { CityAudio } from "./audio";
import { BUILDINGS, type BuildingKey, dayPart } from "./buildings";
import { CityHub } from "./CityHub";
import { AUDIO_KEY, DEFAULT_KEY, readPref, SEEN_KEY, writePref } from "./prefs";
import type { SceneControl } from "./scene";
import styles from "./City.module.css";

export type Ghost = { id: number; name: string; level: number; rank: string; look: Look };
type View = { ghosts: Ghost[]; audio_group: "a" | "b"; visited: string[]; buildings: string[] };
type Visit = { visited: string[]; new: boolean; rewards?: Rewards };

/** A full-body avatar drawn to an <img>, for the canvas. */
async function lookImage(look: Look): Promise<HTMLImageElement> {
  // flushSync does nothing while React is running effects: start from a fresh task.
  await new Promise((r) => setTimeout(r, 0));
  const host = document.createElement("div");
  const root = createRoot(host);
  flushSync(() => root.render(<Avatar look={look} />));
  const svg = host.innerHTML.replace("<svg", '<svg width="240" height="500"');
  root.unmount();
  if (!svg.startsWith("<svg")) throw new Error("avatar did not render");
  const img = new Image();
  img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
  await img.decode();
  return img;
}

/** The colour behind data-rank, read from the stylesheet. */
function rankColor(rank: string): string {
  const el = document.createElement("span");
  el.dataset.rank = rank;
  document.body.appendChild(el);
  const c = getComputedStyle(el).getPropertyValue("--rank").trim();
  el.remove();
  return c || "#a79fd2";
}

function fontVar(name: string, fallback: string): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v ? `${v}, ${fallback}` : fallback;
}

function buildingName(d: Dict, key: string): string {
  return (d.city.buildings as Record<string, string>)[key] ?? key;
}

type Mode = "pending" | "scene" | "hub";

const never = () => () => {};

/** A media query, read on the client (false while server rendering). */
function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (cb) => {
      const m = window.matchMedia(query);
      m.addEventListener("change", cb);
      return () => m.removeEventListener("change", cb);
    },
    () => window.matchMedia(query).matches,
    () => false,
  );
}

/** True once running in the browser. */
function useHydrated(): boolean {
  return useSyncExternalStore(
    never,
    () => true,
    () => false,
  );
}

/** A localStorage flag; the viewer's change in this tab wins over the stored value. */
function useStoredFlag(key: string): [boolean, (on: boolean) => void] {
  const stored = useSyncExternalStore(
    (cb) => {
      window.addEventListener("storage", cb);
      return () => window.removeEventListener("storage", cb);
    },
    () => readPref("local", key) === "1",
    () => false,
  );
  const [choice, setChoice] = useState<boolean | null>(null);
  const set = useCallback(
    (on: boolean) => {
      setChoice(on);
      writePref("local", key, on ? "1" : null);
    },
    [key],
  );
  return [choice ?? stored, set];
}

export function City({ billboard }: { billboard: string }) {
  const d = useDict();
  const router = useRouter();
  const { me, celebrate, toast, ensureGuest } = useViewer();
  const hydrated = useHydrated();
  const still = useMedia("(prefers-reduced-motion: reduce)");
  const mode: Mode = !hydrated ? "pending" : still ? "hub" : "scene";
  const [fallback, setFallback] = useState(false);
  const [view, setView] = useState<View | null>(null);
  const [items, setItems] = useState<Item[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [visited, setVisited] = useState<string[]>([]);
  const signedIn = !!me?.user;

  // The home page sends a viewer here at most once per tab.
  useEffect(() => writePref("session", SEEN_KEY, "1"), []);

  // Who is in town, reloaded when the viewer signs in or out. A first-time
  // visitor gets a guest identity first, so their music group and session
  // length count in the A/B test.
  const viewerKey = me ? (me.user ? `u${me.user.id}` : me.energy ? "guest" : "anon") : null;
  useEffect(() => {
    if (viewerKey === null) return;
    let live = true;
    const load = () =>
      Promise.all([api<View>("/city/ghosts"), api<{ items: Item[] }>("/items")])
        .then(([v, cat]) => {
          if (!live) return;
          setView(v);
          setVisited(v.visited);
          setItems(cat.items);
          setFailed(false);
        })
        .catch(() => live && setFailed(true));
    if (viewerKey === "anon") {
      // On success the viewer becomes "guest" and this effect runs again.
      void ensureGuest().then((m) => {
        if (!m?.energy && live) void load();
      });
    } else void load();
    return () => {
      live = false;
    };
    // ensureGuest changes with every viewer update; the key is what matters.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [viewerKey]);

  // The session length goes in once, when the viewer leaves.
  useEffect(() => {
    const started = performance.now();
    let sent = false;
    const send = () => {
      if (sent) return;
      sent = true;
      const seconds = Math.round((performance.now() - started) / 1000);
      const body = new Blob([JSON.stringify({ seconds })], { type: "application/json" });
      if (!navigator.sendBeacon?.("/api/v1/city/session", body)) {
        void fetch("/api/v1/city/session", { method: "POST", body, keepalive: true, credentials: "same-origin" });
      }
    };
    window.addEventListener("pagehide", send);
    return () => {
      window.removeEventListener("pagehide", send);
      send();
    };
  }, []);

  const playerLook = useMemo<Look | null>(() => {
    if (me?.avatar) return me.avatar;
    if (!items) return null;
    return lookOf(GUEST_LOADOUT, new Map(items.map((it) => [it.key, it])));
  }, [me?.avatar, items]);

  /** Go through a door: record the visit, then open the section. */
  const enter = useCallback(
    async (key: BuildingKey) => {
      const b = BUILDINGS.find((x) => x.key === key);
      if (!b) return;
      if (signedIn) {
        try {
          const res = await api<Visit>("/city/visit", { method: "POST", body: { building: key } });
          setVisited(res.visited);
          if (res.new) celebrate(res.rewards);
        } catch {
          // A missed visit only costs quest progress; the door still opens.
        }
      }
      if (b.href) router.push(b.href);
      else toast(fmt(d.city.soon, { b: buildingName(d, key) }), "info");
    },
    [signedIn, celebrate, router, toast, d],
  );

  if (failed && !view) {
    return (
      <main className={styles.city}>
        <p role="alert" className={styles.failed}>
          {d.common.error}
        </p>
      </main>
    );
  }

  if (mode === "hub" || fallback) {
    return (
      <CityHub
        look={playerLook}
        visited={visited}
        players={view ? view.ghosts.length + 1 : null}
        note={fallback ? d.city.noWebgl : d.city.hubLead}
        onEnter={enter}
      />
    );
  }

  return (
    <Street
      billboard={billboard}
      view={view}
      look={playerLook}
      visited={visited}
      ready={mode === "scene"}
      onEnter={enter}
      onFail={() => setFallback(true)}
    />
  );
}

/** Fills the window below the HUD. */
function useFill<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fit = () => {
      const top = el.getBoundingClientRect().top + window.scrollY;
      el.style.height = `calc(100dvh - ${Math.round(top)}px)`;
    };
    fit();
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, []);
  return ref;
}

function Street({
  billboard,
  view,
  look,
  visited,
  ready,
  onEnter,
  onFail,
}: {
  billboard: string;
  view: View | null;
  look: Look | null;
  visited: string[];
  ready: boolean;
  onEnter: (key: BuildingKey) => Promise<void>;
  onFail: () => void;
}) {
  const d = useDict();
  const main = useFill<HTMLElement>();
  const host = useRef<HTMLDivElement>(null);
  const scene = useRef<SceneControl | null>(null);
  const audio = useRef<CityAudio | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [near, setNear] = useState<BuildingKey | null>(null);
  const [ghost, setGhost] = useState<Ghost | null>(null);
  const [music, setMusic] = useState(false);
  const [byDefault, setDefault] = useStoredFlag(DEFAULT_KEY);
  const touch = useMedia("(pointer: coarse)");
  const entering = useRef(false);

  // Keep the latest callbacks for the scene, which is built once.
  const enterRef = useRef(onEnter);
  const ghostsRef = useRef(view?.ghosts ?? []);
  useEffect(() => {
    enterRef.current = onEnter;
    ghostsRef.current = view?.ghosts ?? [];
  });

  const go = useCallback((key: BuildingKey) => {
    if (entering.current) return;
    entering.current = true;
    audio.current?.chime();
    void enterRef.current(key).finally(() => {
      entering.current = false;
    });
  }, []);

  // Build the street once the viewer's look and the ghosts are known.
  const ready2 = ready && !!view && !!look;
  useEffect(() => {
    if (!ready2 || !view || !look || !host.current) return;
    let cancelled = false;
    let control: SceneControl | null = null;
    const parent = host.current;
    (async () => {
      try {
        const [{ createScene }, player, walkers] = await Promise.all([
          import("./scene"),
          lookImage(look),
          Promise.all(
            view.ghosts.map(async (g) => ({
              id: g.id,
              name: g.name,
              rank: g.rank,
              rankColor: rankColor(g.rank),
              image: await lookImage(g.look),
            })),
          ),
        ]);
        if (cancelled) return;
        const signs = Object.fromEntries(
          BUILDINGS.map((b) => [b.key, (d.city.signs as Record<string, string>)[b.key]]),
        );
        control = await createScene({
          parent,
          signs: signs as Record<BuildingKey, string>,
          fontDisplay: fontVar("--font-display", "system-ui, sans-serif"),
          fontBody: fontVar("--font-body", "system-ui, sans-serif"),
          player,
          ghosts: walkers,
          billboard,
          part: dayPart(new Date()),
          onNear: setNear,
          onArrive: go,
          onGhost: (id) => setGhost(ghostsRef.current.find((g) => g.id === id) ?? null),
        });
        if (cancelled) {
          control.destroy();
          return;
        }
        scene.current = control;
        setLoaded(true);
      } catch (err) {
        console.warn("city: the street could not be drawn", err);
        if (!cancelled) onFail();
      }
    })();
    return () => {
      cancelled = true;
      control?.destroy();
      scene.current = null;
    };
    // The street is built once per page view; later look changes wait for the next visit.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready2]);

  // Music: group A starts muted, group B plays after the first tap; a choice
  // the viewer made before wins.
  useEffect(() => {
    if (!view) return;
    const a = new CityAudio();
    audio.current = a;
    const saved = readPref("local", AUDIO_KEY);
    const want = saved ? saved === "on" : view.audio_group === "b";
    const first = () => {
      if (want) {
        a.start();
        setMusic(true);
      }
    };
    window.addEventListener("pointerdown", first, { once: true });
    window.addEventListener("keydown", first, { once: true });
    return () => {
      window.removeEventListener("pointerdown", first);
      window.removeEventListener("keydown", first);
      a.close();
      audio.current = null;
    };
  }, [view]);

  const toggleMusic = (e: React.MouseEvent) => {
    e.stopPropagation();
    const a = audio.current;
    if (!a) return;
    if (a.playing) a.stop();
    else a.start();
    setMusic(a.playing);
    writePref("local", AUDIO_KEY, a.playing ? "on" : "off");
  };

  // Keyboard: walk with arrows or A/D, go in with Enter, E or up.
  const nearRef = useRef(near);
  useEffect(() => {
    nearRef.current = near;
  }, [near]);
  useEffect(() => {
    const typing = (t: EventTarget | null) =>
      t instanceof HTMLElement && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName));
    let held: -1 | 0 | 1 = 0;
    const down = (e: KeyboardEvent) => {
      if (typing(e.target) || e.altKey || e.ctrlKey || e.metaKey) return;
      const k = e.key.toLowerCase();
      if (k === "arrowleft" || k === "a") held = -1;
      else if (k === "arrowright" || k === "d") held = 1;
      else if (k === "escape") {
        setGhost(null);
        return;
      } else if ((k === "enter" || k === "e" || k === "arrowup") && nearRef.current) {
        // Enter on a focused button or link belongs to that control.
        if (k === "enter" && e.target instanceof HTMLElement && e.target.closest("button, a")) return;
        e.preventDefault();
        go(nearRef.current);
        return;
      } else return;
      e.preventDefault();
      scene.current?.hold(held);
    };
    const up = (e: KeyboardEvent) => {
      const k = e.key.toLowerCase();
      const dir = k === "arrowleft" || k === "a" ? -1 : k === "arrowright" || k === "d" ? 1 : 0;
      if (dir !== 0 && dir === held) {
        held = 0;
        scene.current?.hold(0);
      }
    };
    const blur = () => {
      held = 0;
      scene.current?.hold(0);
    };
    window.addEventListener("keydown", down);
    window.addEventListener("keyup", up);
    window.addEventListener("blur", blur);
    return () => {
      window.removeEventListener("keydown", down);
      window.removeEventListener("keyup", up);
      window.removeEventListener("blur", blur);
    };
  }, [go]);

  const nearB = near ? BUILDINGS.find((b) => b.key === near) : null;

  return (
    <main ref={main} className={styles.city} aria-label={d.city.title}>
      <div className={styles.stage}>
        <div ref={host} className={styles.canvas} />
        {!loaded && (
          <p className={styles.loading} role="status">
            {d.city.loading}
          </p>
        )}
        <div className={styles.top}>
          <div className={styles.topLeft}>
            <h1 className={styles.title}>{d.city.title}</h1>
            {view && <span className={styles.chip}>{fmt(d.city.players, { n: view.ghosts.length + 1 })}</span>}
            {visited.length > 0 && <span className={styles.chip}>{fmt(d.city.visited, { n: visited.length })}</span>}
          </div>
          <div className={styles.topRight}>
            <button
              type="button"
              className={`${styles.round} ${music ? styles.on : ""}`}
              aria-pressed={music}
              aria-label={music ? d.city.musicOn : d.city.musicOff}
              title={music ? d.city.musicOn : d.city.musicOff}
              onClick={toggleMusic}
              disabled={!view}
            >
              <svg viewBox="0 0 24 24" aria-hidden>
                <path d="M9 18V5l11-2v13" />
                <circle cx="6" cy="18" r="3" />
                <circle cx="17" cy="16" r="3" />
                {!music && <path d="M3 3l18 18" className={styles.slash} />}
              </svg>
            </button>
            <Link href="/" className={`btn btn-quiet ${styles.fast}`}>
              {d.city.fast}
            </Link>
          </div>
        </div>
        {nearB && loaded && (
          <button
            type="button"
            className={styles.door}
            style={{ "--sign": nearB.neon } as React.CSSProperties}
            onClick={() => go(nearB.key)}
          >
            {fmt(d.city.enter, { b: buildingName(d, nearB.key) })}
            {!touch && <kbd>Enter</kbd>}
          </button>
        )}
        {ghost && <GhostCard ghost={ghost} onClose={() => setGhost(null)} />}
      </div>
      <nav className={styles.dock} aria-label={d.city.map}>
        <ul className={styles.strip} role="list">
          {BUILDINGS.map((b) => (
            <li key={b.key}>
              <button
                type="button"
                className={styles.stop}
                style={{ "--sign": b.neon } as React.CSSProperties}
                aria-current={near === b.key ? "location" : undefined}
                onClick={() => (near === b.key ? go(b.key) : scene.current?.walkTo(b.key))}
                disabled={!loaded}
              >
                <span className={styles.dot} aria-hidden />
                {buildingName(d, b.key)}
                {visited.includes(b.key) && (
                  <>
                    <span className={styles.tick} aria-hidden>
                      ✓
                    </span>
                    <span className="sr-only">, {d.city.visitedMark}</span>
                  </>
                )}
              </button>
            </li>
          ))}
        </ul>
        <div className={styles.foot}>
          <p>{touch ? d.city.controlsTouch : d.city.controls}</p>
          <label className={styles.check}>
            <input type="checkbox" checked={byDefault} onChange={(e) => setDefault(e.target.checked)} />
            {d.city.openByDefault}
          </label>
        </div>
      </nav>
    </main>
  );
}

function GhostCard({ ghost, onClose }: { ghost: Ghost; onClose: () => void }) {
  const d = useDict();
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => close.current?.focus(), [ghost.id]);
  return (
    <aside className={`panel ${styles.ghost}`} data-rank={ghost.rank} aria-label={ghost.name}>
      <div className={styles.ghostBust}>
        <Avatar look={ghost.look} crop="bust" />
      </div>
      <div>
        <p className={styles.ghostName}>{ghost.name}</p>
        <p className={styles.ghostMeta}>
          <span className={styles.rank}>{ghost.rank}</span>
          {fmt(d.city.level, { n: ghost.level })}
        </p>
      </div>
      <button ref={close} type="button" className={styles.close} onClick={onClose} aria-label={d.city.close}>
        ×
      </button>
    </aside>
  );
}
