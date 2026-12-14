"use client";
// The still City: one illustrated row of facades, each a door into its
// section. Shown with prefers-reduced-motion, and when the street cannot be
// drawn (no WebGL).

import Link from "next/link";
import { fmt } from "@/lib/i18n";
import type { Look } from "@/lib/types";
import { Avatar } from "../Avatar";
import { useDict } from "../providers";
import { BUILDINGS, type BuildingKey } from "./buildings";
import styles from "./City.module.css";

export function CityHub({
  look,
  visited,
  players,
  note,
  onEnter,
}: {
  look: Look | null;
  visited: string[];
  players: number | null;
  note: string;
  onEnter: (key: BuildingKey) => Promise<void>;
}) {
  const d = useDict();
  const names = d.city.buildings as Record<string, string>;
  const signs = d.city.signs as Record<string, string>;
  const tallest = Math.max(...BUILDINGS.map((b) => b.height));

  return (
    <main className={`page ${styles.hub}`}>
      <header className={styles.hubHead}>
        <div className={styles.hubFigure}>{look && <Avatar look={look} />}</div>
        <div>
          <h1>{d.city.title}</h1>
          <p>{note}</p>
          <p className={styles.hubMeta}>
            {players !== null && <span className={styles.chip}>{fmt(d.city.players, { n: players })}</span>}
            {visited.length > 0 && <span className={styles.chip}>{fmt(d.city.visited, { n: visited.length })}</span>}
            <Link href="/" className="btn btn-quiet">
              {d.city.fast}
            </Link>
          </p>
        </div>
      </header>
      <ul className={styles.facades} role="list">
        {BUILDINGS.map((b) => {
          const style = {
            "--sign": b.neon,
            "--wall": b.wall[0],
            "--wall-shade": b.wall[1],
            "--tall": b.height / tallest,
          } as React.CSSProperties;
          const body = (
            <>
              <span className={styles.facadeSign} aria-hidden>
                {signs[b.key]}
              </span>
              <span className={styles.facadeName}>
                {names[b.key]}
                {visited.includes(b.key) && (
                  <>
                    <span className={styles.tick} aria-hidden>
                      ✓
                    </span>
                    <span className="sr-only">, {d.city.visitedMark}</span>
                  </>
                )}
              </span>
              {!b.href && <span className={styles.facadeSoon}>{d.city.soonShort}</span>}
            </>
          );
          return (
            <li key={b.key} className={styles.facade} style={style}>
              {b.href ? (
                <Link
                  href={b.href}
                  className={styles.facadeDoor}
                  onClick={(e) => {
                    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                    e.preventDefault();
                    void onEnter(b.key);
                  }}
                >
                  {body}
                </Link>
              ) : (
                <button type="button" className={styles.facadeDoor} onClick={() => void onEnter(b.key)}>
                  {body}
                </button>
              )}
            </li>
          );
        })}
      </ul>
    </main>
  );
}
