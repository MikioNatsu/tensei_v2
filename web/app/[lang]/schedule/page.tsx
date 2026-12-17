import type { Metadata } from "next";
import Link from "next/link";
import { Suspense } from "react";
import { PosterArt } from "@/components/Poster";
import { ScheduleSeen } from "@/components/ScheduleSeen";
import { getSchedule } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title, type Dict } from "@/lib/i18n";
import { dayLabel, timeOnly } from "@/lib/time";
import styles from "./schedule.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.schedule.title, description: d.schedule.lead };
}

export default async function SchedulePage() {
  const d = await getDict();
  return (
    <main className={`page ${styles.schedule}`}>
      <header className={styles.head}>
        <h1 className={styles.title}>{d.schedule.title}</h1>
        <p className={styles.lead}>{d.schedule.lead}</p>
      </header>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Days d={d} />
      </Suspense>
      <ScheduleSeen />
    </main>
  );
}

async function Days({ d }: { d: Dict }) {
  const s = await getSchedule().catch(() => null);
  if (!s) return <p className={styles.note}>{d.common.error}</p>;
  return (
    <ol className={styles.days}>
      {s.days.map((day, i) => (
        <li key={day.date} className={styles.day} data-today={day.date === s.today || undefined}>
          <h2 className={styles.dayHead}>
            <span>{i === 0 ? d.schedule.today : i === 1 ? d.schedule.tomorrow : dayLabel(day.date, d.locale)}</span>
            {i < 2 && <span className={styles.dayDate}>{dayLabel(day.date, d.locale)}</span>}
          </h2>
          {day.slots.length === 0 ? (
            <p className={styles.note}>{d.schedule.empty}</p>
          ) : (
            <ul className={styles.slots}>
              {day.slots.map((slot) => {
                const href = slot.released ? `/anime/${slot.slug}/${slot.number}` : `/anime/${slot.slug}`;
                return (
                  <li key={`${slot.anime_id}-${slot.number}`}>
                    <Link href={href} className={styles.slot} data-released={slot.released || undefined}>
                      <time className={styles.time} dateTime={slot.at}>
                        {timeOnly(slot.at, d.locale)}
                      </time>
                      <span className={styles.poster} aria-hidden>
                        <PosterArt id={slot.anime_id} url={slot.poster_url} title={title(slot, d.lang)} />
                      </span>
                      <span className={styles.info}>
                        <span className={styles.name}>{title(slot, d.lang)}</span>
                        <span className={styles.ep}>
                          {fmt(d.schedule.episode, { n: slot.number })}
                          {slot.episodes_total ? ` · ${fmt(d.schedule.of, { n: slot.number, total: slot.episodes_total })}` : ""}
                          {slot.vip_only && <span className={styles.vip}> {d.schedule.vip}</span>}
                        </span>
                      </span>
                      <span className={styles.state}>{slot.released ? d.schedule.out : d.schedule.soon}</span>
                    </Link>
                  </li>
                );
              })}
            </ul>
          )}
        </li>
      ))}
    </ol>
  );
}
