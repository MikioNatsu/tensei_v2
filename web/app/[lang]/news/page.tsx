import type { Metadata } from "next";
import Link from "next/link";
import { Suspense } from "react";
import { listNews } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title, type Dict } from "@/lib/i18n";
import { dateLong } from "@/lib/time";
import type { NewsCard } from "@/lib/types";
import styles from "./news.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.news.title, description: d.news.lead };
}

const KINDS = ["news", "announcement", "release", "review", "guide", "industry"];

export default async function News({ searchParams }: PageProps<"/[lang]/news">) {
  const d = await getDict();
  return (
    <main className={`page ${styles.news}`}>
      <header className={styles.head}>
        <h1 className={styles.title}>{d.news.title}</h1>
        <p className={styles.lead}>{d.news.lead}</p>
      </header>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Feed d={d} searchParams={searchParams} />
      </Suspense>
    </main>
  );
}

function one(v: string | string[] | undefined): string {
  return (Array.isArray(v) ? v[0] : v)?.trim() ?? "";
}

async function Feed({ d, searchParams }: { d: Dict; searchParams: PageProps<"/[lang]/news">["searchParams"] }) {
  const raw = await searchParams;
  const kind = KINDS.includes(one(raw.kind)) ? one(raw.kind) : "";
  const page = Math.max(1, Number(one(raw.page)) || 1);
  const q = new URLSearchParams({ limit: "12" });
  if (kind) q.set("kind", kind);
  if (page > 1) q.set("page", String(page));
  q.sort();
  const res = await listNews(q.toString()).catch(() => null);
  const pages = res ? Math.max(1, Math.ceil(res.total / res.limit)) : 1;
  const href = (k: string, p = 1) => {
    const h = new URLSearchParams();
    if (k) h.set("kind", k);
    if (p > 1) h.set("page", String(p));
    return h.size ? `/news?${h}` : "/news";
  };

  return (
    <>
      <nav className={styles.kinds} aria-label={d.news.title}>
        {["", ...KINDS].map((k) => (
          <Link key={k || "all"} href={href(k)} aria-current={k === kind ? "page" : undefined}>
            {k ? d.news.kinds[k] : d.news.all}
          </Link>
        ))}
      </nav>
      {!res || res.items.length === 0 ? (
        <p className={styles.note}>{d.news.empty}</p>
      ) : (
        <ol className={styles.grid}>
          {res.items.map((n, i) => (
            <Card key={n.slug} n={n} d={d} lead={i === 0 && page === 1} />
          ))}
        </ol>
      )}
      {pages > 1 && res && (
        <nav className={styles.pager} aria-label={fmt(d.catalog.page, { p: res.page })}>
          {res.page > 1 && (
            <Link className="btn btn-quiet" href={href(kind, res.page - 1)}>
              {d.news.newer}
            </Link>
          )}
          <span>{fmt(d.catalog.page, { p: res.page })}</span>
          {res.page < pages && (
            <Link className="btn btn-quiet" href={href(kind, res.page + 1)}>
              {d.news.older}
            </Link>
          )}
        </nav>
      )}
    </>
  );
}

function Card({ n, d, lead }: { n: NewsCard; d: Dict; lead: boolean }) {
  const t = title(n, d.lang);
  const summary = (d.lang === "ru" ? n.summary_ru : n.summary_uz) || n.summary_uz;
  return (
    <li className={`${styles.card} ${lead ? styles.leadCard : ""}`}>
      <Link href={`/news/${n.slug}`} className={styles.cardLink}>
        <span className={styles.cover} data-kind={n.kind}>
          {n.cover_url ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img src={n.cover_url} alt="" loading="lazy" />
          ) : (
            <span className={styles.coverMark} aria-hidden>
              {d.news.kinds[n.kind]}
            </span>
          )}
        </span>
        <span className={styles.cardBody}>
          <span className={styles.meta}>
            <span className={styles.kind} data-kind={n.kind}>
              {d.news.kinds[n.kind] ?? n.kind}
            </span>
            {n.pinned && <span className={styles.pin}>{d.news.pinned}</span>}
            <time dateTime={n.published_at}>{dateLong(n.published_at, d.locale)}</time>
          </span>
          <span className={styles.cardTitle}>{t}</span>
          {summary && <span className={styles.summary}>{summary}</span>}
          {n.anime && <span className={styles.anime}>{title(n.anime, d.lang)}</span>}
        </span>
      </Link>
    </li>
  );
}
