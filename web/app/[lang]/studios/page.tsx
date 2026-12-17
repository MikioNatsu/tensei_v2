import type { Metadata } from "next";
import Link from "next/link";
import { Suspense } from "react";
import { listStudios } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, num, type Dict } from "@/lib/i18n";
import { StudioAvatar } from "./Avatar";
import styles from "./studios.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.studios.title, description: d.studios.lead };
}

export default async function Studios() {
  const d = await getDict();
  return (
    <main className={`page ${styles.studios}`}>
      <header className={styles.head}>
        <h1 className={styles.title}>{d.studios.title}</h1>
        <p className={styles.lead}>{d.studios.lead}</p>
      </header>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <List d={d} />
      </Suspense>
    </main>
  );
}

async function List({ d }: { d: Dict }) {
  const items = await listStudios().catch(() => []);
  if (items.length === 0) return <p className={styles.note}>{d.studios.empty}</p>;
  return (
    <ul className={styles.grid}>
      {items.map((s) => (
        <li key={s.id}>
          <Link href={`/studios/${s.slug}`} className={styles.card}>
            <StudioAvatar name={s.name} url={s.avatar_url} />
            <span>
              <span className={styles.name}>
                {s.name}
                {s.verified && (
                  <span className={styles.badge} title={d.studios.verified}>
                    ✓<span className="sr-only">{d.studios.verified}</span>
                  </span>
                )}
              </span>
              <span className={styles.meta}>
                {fmt(d.studios.followers, { n: num(s.followers) })} ·{" "}
                {fmt(d.studios.animeCount, { n: num(s.anime_count) })}
              </span>
            </span>
            {s.description && <span className={styles.desc}>{s.description}</span>}
          </Link>
        </li>
      ))}
    </ul>
  );
}
