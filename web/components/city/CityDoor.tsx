"use client";
// The way into the City from the home page, and the "open the City first"
// setting: a viewer who turned it on lands on /city once per tab.

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { useDict } from "../providers";
import { BUILDINGS } from "./buildings";
import { DEFAULT_KEY, readPref, SEEN_KEY } from "./prefs";
import styles from "./CityDoor.module.css";

export function CityDoor() {
  const d = useDict();
  const router = useRouter();

  useEffect(() => {
    if (readPref("local", DEFAULT_KEY) === "1" && !readPref("session", SEEN_KEY)) router.replace("/city");
  }, [router]);

  const tallest = Math.max(...BUILDINGS.map((b) => b.height));
  return (
    <section className={styles.door} aria-labelledby="city-door">
      <div className={styles.skyline} aria-hidden>
        {BUILDINGS.map((b) => (
          <span
            key={b.key}
            style={{ "--sign": b.neon, "--wall": b.wall[0], "--tall": b.height / tallest } as React.CSSProperties}
          />
        ))}
      </div>
      <div className={styles.text}>
        <h2 id="city-door">{d.city.title}</h2>
        <p>{d.city.ctaLead}</p>
      </div>
      <Link href="/city" className={`btn ${styles.go}`}>
        {d.city.cta}
      </Link>
    </section>
  );
}
