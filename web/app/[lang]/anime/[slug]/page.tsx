import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import { EpisodeGrid } from "@/components/EpisodeGrid";
import { AnimeActions } from "@/components/Follow";
import { PosterArt } from "@/components/Poster";
import { getAnime } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title } from "@/lib/i18n";
import styles from "./anime.module.css";

export async function generateMetadata({ params }: PageProps<"/[lang]/anime/[slug]">): Promise<Metadata> {
  const [{ slug }, d] = await Promise.all([params, getDict()]);
  const a = await getAnime(slug);
  if (!a) return {};
  return {
    title: title(a, d.lang),
    description: ((d.lang === "ru" ? a.synopsis_ru : a.synopsis_uz) || a.synopsis_uz).slice(0, 160),
  };
}

export default function AnimePage({ params }: PageProps<"/[lang]/anime/[slug]">) {
  return (
    <main className="page">
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Anime params={params} />
      </Suspense>
    </main>
  );
}

async function Anime({ params }: { params: PageProps<"/[lang]/anime/[slug]">["params"] }) {
  const { slug } = await params;
  const [a, d] = await Promise.all([getAnime(slug), getDict()]);
  if (!a) notFound();
  const name = title(a, d.lang);
  const synopsis = (d.lang === "ru" ? a.synopsis_ru : a.synopsis_uz) || a.synopsis_uz;
  const facts: [string, string][] = [
    [d.catalog.kind, d.kinds[a.kind] ?? a.kind],
    [d.catalog.status, d.statuses[a.status] ?? a.status],
  ];
  if (a.year) facts.push(["", String(a.year)]);
  if (a.episodes_total) facts.push(["", fmt(d.anime.episodesTotal, { n: a.episodes_total })]);
  if (a.age_rating) facts.push(["", a.age_rating]);
  const studios = new Map<string, string>();
  for (const n of a.episodes) {
    for (const dub of n.dubs) {
      if (dub.fandub_slug && dub.fandub_name) studios.set(dub.fandub_slug, dub.fandub_name);
    }
  }

  return (
    <article className={styles.anime}>
      <header className={styles.head}>
        <div className={styles.poster}>
          <PosterArt id={a.id} url={a.poster_url} title={name} />
        </div>
        <div className={styles.info}>
          <h1 className={styles.title}>{name}</h1>
          {a.title_original && a.title_original !== name && <p className={styles.original}>{a.title_original}</p>}
          <ul className={styles.facts}>
            {a.score !== null && (
              <li className={styles.score} aria-label={`${d.anime.score}: ${a.score.toFixed(1)}`}>
                {a.score.toFixed(1)}
              </li>
            )}
            {a.vip_only && <li className={styles.vip}>{d.anime.vipOnly}</li>}
            {facts.map(([k, v]) => (
              <li key={k + v}>
                {k ? <span className="sr-only">{k}: </span> : null}
                {v}
              </li>
            ))}
          </ul>
          {a.genres.length > 0 && (
            <ul className={styles.genres}>
              {a.genres.map((g) => (
                <li key={g.id}>
                  <Link href={`/catalog?genre=${g.slug}`}>{d.lang === "ru" ? g.name_ru : g.name_uz}</Link>
                </li>
              ))}
            </ul>
          )}
          {synopsis && <p className={styles.synopsis}>{synopsis}</p>}
          {a.episodes.length > 0 && (
            <Link href={`/anime/${a.slug}/${a.episodes[0].number}`} className="btn">
              {d.home.watch}
            </Link>
          )}
          {studios.size > 0 && (
            <p className={styles.studios}>
              <span>{d.anime.studios}: </span>
              {[...studios].map(([slug, name], i) => (
                <span key={slug}>
                  {i > 0 && ", "}
                  <Link href={`/studios/${slug}`}>{name}</Link>
                </span>
              ))}
            </p>
          )}
          <AnimeActions animeId={a.id} rating={a.rating ?? { avg: 0, count: 0 }} />
        </div>
      </header>
      <section aria-labelledby="episodes" className={styles.episodes}>
        <h2 id="episodes">{d.anime.episodes}</h2>
        <EpisodeGrid animeId={a.id} slug={a.slug} vipOnly={a.vip_only} episodes={a.episodes} />
      </section>
    </article>
  );
}
