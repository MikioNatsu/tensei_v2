import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import { Comments } from "@/components/Comments";
import { EpisodeGrid } from "@/components/EpisodeGrid";
import { Player } from "@/components/Player";
import { WatchInBot } from "@/components/WatchInBot";
import { getAnime } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title } from "@/lib/i18n";
import styles from "./watch.module.css";

type Props = PageProps<"/[lang]/anime/[slug]/[number]">;

async function load(params: Props["params"]) {
  const { slug, number } = await params;
  const n = Number(number);
  const a = Number.isInteger(n) && n > 0 ? await getAnime(slug) : null;
  const ep = a?.episodes.find((e) => e.number === n);
  return a && ep ? { a, ep } : null;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const [found, d] = await Promise.all([load(params), getDict()]);
  if (!found) return {};
  return { title: `${title(found.a, d.lang)}, ${fmt(d.anime.episode, { n: found.ep.number })}` };
}

export default function Watch({ params }: Props) {
  return (
    <main className={`page ${styles.watch}`}>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <WatchContent params={params} />
      </Suspense>
    </main>
  );
}

async function WatchContent({ params }: { params: Props["params"] }) {
  const [found, d] = await Promise.all([load(params), getDict()]);
  if (!found) notFound();
  const { a, ep } = found;
  return (
    <>
      <header className={styles.head}>
        <Link href={`/anime/${a.slug}`} className={styles.back}>
          {title(a, d.lang)}
        </Link>
        <h1 className={styles.title}>
          {fmt(d.anime.episode, { n: ep.number })}
          {ep.title ? `: ${ep.title}` : ""}
        </h1>
        {ep.dubs[0] && <WatchInBot episodeId={ep.dubs[0].episode_id} className={styles.bot} />}
      </header>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Player slug={a.slug} number={ep.number} dubs={ep.dubs} episodes={a.episodes} />
      </Suspense>
      <section aria-labelledby="episodes" className={styles.episodes}>
        <h2 id="episodes">{d.anime.episodes}</h2>
        <EpisodeGrid animeId={a.id} slug={a.slug} vipOnly={a.vip_only} episodes={a.episodes} current={ep.number} />
      </section>
      <Comments slug={a.slug} number={ep.number} />
    </>
  );
}
