import Link from "next/link";
import { connection } from "next/server";
import { Suspense } from "react";
import { CityDoor } from "@/components/city/CityDoor";
import { ContinueRow } from "@/components/ContinueRow";
import { PosterArt, PosterCard, Row } from "@/components/Poster";
import { getAnime, latestEpisodes, listAnime } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title } from "@/lib/i18n";
import styles from "./page.module.css";

export default function Home() {
  return (
    <main className={`page ${styles.home}`}>
      <Suspense fallback={<div className={styles.heroSkeleton} aria-hidden />}>
        <Featured />
      </Suspense>
      <CityDoor />
      <ContinueRow />
      <Suspense fallback={<div className={styles.rowSkeleton} aria-hidden />}>
        <Rows />
      </Suspense>
    </main>
  );
}

/** The hero: the best-rated title that everyone can watch. */
async function Featured() {
  await connection();
  const d = await getDict();
  const top = await listAnime("sort=score&limit=6");
  const pick = top.items.find((a) => !a.vip_only) ?? top.items[0];
  if (!pick) return <p className={styles.empty}>{d.home.empty}</p>;
  const a = await getAnime(pick.slug);
  if (!a) return null;
  const name = title(a, d.lang);
  const synopsis = (d.lang === "ru" ? a.synopsis_ru : a.synopsis_uz) || a.synopsis_uz;
  const facts = [
    d.kinds[a.kind] ?? a.kind,
    a.year,
    a.episodes_total && fmt(d.anime.episodesTotal, { n: a.episodes_total }),
  ]
    .filter(Boolean)
    .join(", ");
  return (
    <section className={styles.hero} aria-labelledby="featured-title">
      {a.banner_url && (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={a.banner_url} alt="" className={styles.banner} />
      )}
      <div className={styles.heroPoster}>
        <PosterArt id={a.id} url={a.poster_url} title={name} />
      </div>
      <div className={styles.heroText}>
        <p className={styles.facts}>
          {a.score !== null && <span className={styles.score}>{a.score.toFixed(1)}</span>}
          {facts}
        </p>
        <h1 id="featured-title" className={styles.heroTitle}>
          {name}
        </h1>
        {a.title_original && a.title_original !== name && <p className={styles.original}>{a.title_original}</p>}
        {synopsis && <p className={styles.synopsis}>{synopsis}</p>}
        <div className={styles.actions}>
          {a.episodes.length > 0 && (
            <Link href={`/anime/${a.slug}/${a.episodes[0].number}`} className="btn">
              {d.home.watch}
            </Link>
          )}
          <Link href={`/anime/${a.slug}`} className="btn btn-quiet">
            {d.home.details}
          </Link>
        </div>
      </div>
    </section>
  );
}

async function Rows() {
  await connection();
  const d = await getDict();
  const [latest, top, popular] = await Promise.all([
    latestEpisodes(),
    listAnime("sort=score&limit=12"),
    listAnime("sort=popular&limit=12"),
  ]);
  return (
    <>
      {latest.length > 0 && (
        <Row title={d.home.latest}>
          {latest.map((e) => (
            <PosterCard
              key={e.id}
              href={`/anime/${e.slug}/${e.number}`}
              id={e.anime_id}
              posterUrl={e.poster_url}
              title={title(e, d.lang)}
              badge={fmt(d.home.episodeShort, { n: e.number })}
              badgeTone={
                e.access_tier === "vip" || (e.early_until && new Date(e.early_until) > new Date()) ? "vip" : "info"
              }
            />
          ))}
        </Row>
      )}
      {[
        { label: d.home.top, items: top.items },
        { label: d.home.popular, items: popular.items },
      ].map(
        (r) =>
          r.items.length > 0 && (
            <Row key={r.label} title={r.label}>
              {r.items.map((a) => (
                <PosterCard
                  key={a.id}
                  href={`/anime/${a.slug}`}
                  id={a.id}
                  posterUrl={a.poster_url}
                  title={title(a, d.lang)}
                  sub={[d.kinds[a.kind] ?? a.kind, a.year].filter(Boolean).join(", ")}
                  badge={a.vip_only ? "VIP" : a.score !== null ? a.score.toFixed(1) : undefined}
                  badgeTone={a.vip_only ? "vip" : "score"}
                />
              ))}
            </Row>
          ),
      )}
    </>
  );
}
