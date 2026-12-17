import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import { Markdown } from "@/components/Markdown";
import { getNews } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { title } from "@/lib/i18n";
import { dateLong } from "@/lib/time";
import styles from "../news.module.css";

type Props = PageProps<"/[lang]/news/[slug]">;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const [{ slug }, d] = await Promise.all([params, getDict()]);
  const n = await getNews(slug);
  if (!n) return {};
  const summary = (d.lang === "ru" ? n.summary_ru : n.summary_uz) || n.summary_uz;
  return {
    title: title(n, d.lang),
    description: summary || undefined,
    openGraph: n.cover_url ? { images: [n.cover_url] } : undefined,
  };
}

export default function NewsPostPage({ params }: Props) {
  return (
    <main className={`page ${styles.post}`}>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Post params={params} />
      </Suspense>
    </main>
  );
}

async function Post({ params }: { params: Props["params"] }) {
  const [{ slug }, d] = await Promise.all([params, getDict()]);
  const n = await getNews(slug);
  if (!n) notFound();
  const body = (d.lang === "ru" ? n.body_ru : n.body_uz) || n.body_uz;
  const summary = (d.lang === "ru" ? n.summary_ru : n.summary_uz) || n.summary_uz;
  return (
    <article className={styles.article}>
      <Link href="/news" className={styles.back}>
        {d.news.back}
      </Link>
      <header className={styles.articleHead}>
        <span className={styles.meta}>
          <span className={styles.kind} data-kind={n.kind}>
            {d.news.kinds[n.kind] ?? n.kind}
          </span>
          <time dateTime={n.published_at}>{dateLong(n.published_at, d.locale)}</time>
        </span>
        <h1 className={styles.articleTitle}>{title(n, d.lang)}</h1>
        {summary && <p className={styles.lead}>{summary}</p>}
      </header>
      {n.cover_url && (
        // eslint-disable-next-line @next/next/no-img-element
        <img className={styles.hero} src={n.cover_url} alt="" />
      )}
      <Markdown source={body} className={`panel ${styles.prose}`} />
      <footer className={styles.articleFoot}>
        {n.anime && (
          <Link href={`/anime/${n.anime.slug}`} className="btn">
            {d.news.anime}: {title(n.anime, d.lang)}
          </Link>
        )}
        {n.source_url && (
          <a href={n.source_url} target="_blank" rel="noopener noreferrer nofollow" className={styles.source}>
            {d.news.source}: {n.source_name || new URL(n.source_url).hostname}
          </a>
        )}
        {n.tags.length > 0 && (
          <ul className={styles.tags}>
            {n.tags.map((t) => (
              <li key={t}>#{t}</li>
            ))}
          </ul>
        )}
      </footer>
    </article>
  );
}
