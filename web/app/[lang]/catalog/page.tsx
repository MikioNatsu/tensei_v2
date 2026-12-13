import type { Metadata } from "next";
import Form from "next/form";
import Link from "next/link";
import { Suspense } from "react";
import { PosterCard } from "@/components/Poster";
import { getGenres, listAnime } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title, type Dict } from "@/lib/i18n";
import styles from "./catalog.module.css";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getDict()).catalog.title };
}

const FILTERS = ["q", "genre", "kind", "status", "year", "sort", "page"] as const;

export default async function Catalog({ searchParams }: PageProps<"/[lang]/catalog">) {
  const d = await getDict();
  return (
    <main className={`page ${styles.catalog}`}>
      <h1 className={styles.title}>{d.catalog.title}</h1>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Results d={d} searchParams={searchParams} />
      </Suspense>
    </main>
  );
}

async function Results({ d, searchParams }: { d: Dict; searchParams: PageProps<"/[lang]/catalog">["searchParams"] }) {
  const raw = await searchParams;
  const params = new URLSearchParams();
  for (const k of FILTERS) {
    const v = raw[k];
    const s = (Array.isArray(v) ? v[0] : v)?.trim();
    if (s) params.set(k, s);
  }
  params.sort();
  const [genres, page] = await Promise.all([getGenres(), listAnime(params.toString()).catch(() => null)]);
  const current = Object.fromEntries(params);
  const pages = page ? Math.max(1, Math.ceil(page.total / page.limit)) : 1;
  const pageHref = (p: number) => {
    const q = new URLSearchParams(params);
    q.set("page", String(p));
    return `/catalog?${q}`;
  };

  return (
    <>
      <Form action="/catalog" className={`panel ${styles.filters}`} key={params.toString()}>
        <label className={styles.search}>
          <span className="sr-only">{d.catalog.search}</span>
          <input type="search" name="q" defaultValue={current.q} placeholder={d.catalog.search} maxLength={100} />
        </label>
        <Select
          name="genre"
          label={d.catalog.genre}
          any={d.catalog.any}
          value={current.genre}
          options={genres.map((g) => [g.slug, d.lang === "ru" ? g.name_ru : g.name_uz])}
        />
        <Select
          name="kind"
          label={d.catalog.kind}
          any={d.catalog.any}
          value={current.kind}
          options={Object.entries(d.kinds)}
        />
        <Select
          name="status"
          label={d.catalog.status}
          any={d.catalog.any}
          value={current.status}
          options={Object.entries(d.statuses)}
        />
        <Select name="sort" label={d.catalog.sort} value={current.sort} options={Object.entries(d.catalog.sorts)} />
        <div className={styles.buttons}>
          <button type="submit" className="btn">
            {d.catalog.apply}
          </button>
          {params.size > 0 && (
            <Link href="/catalog" className="btn btn-quiet">
              {d.catalog.reset}
            </Link>
          )}
        </div>
      </Form>

      {!page ? (
        <p className={styles.note} role="status">
          {d.catalog.empty}
        </p>
      ) : (
        <>
          <p className={styles.note} role="status">
            {fmt(d.catalog.results, { n: page.total })}
          </p>
          {page.items.length === 0 ? null : (
            <div className={styles.grid}>
              {page.items.map((a) => (
                <PosterCard
                  key={a.id}
                  href={`/anime/${a.slug}`}
                  id={a.id}
                  posterUrl={a.poster_url}
                  title={title(a, d.lang)}
                  sub={[d.kinds[a.kind] ?? a.kind, a.year, d.statuses[a.status]].filter(Boolean).join(", ")}
                  badge={a.vip_only ? "VIP" : a.score !== null ? a.score.toFixed(1) : undefined}
                  badgeTone={a.vip_only ? "vip" : "score"}
                />
              ))}
            </div>
          )}
          {pages > 1 && (
            <nav className={styles.pager} aria-label={fmt(d.catalog.page, { p: page.page })}>
              {page.page > 1 && (
                <Link className="btn btn-quiet" href={pageHref(page.page - 1)}>
                  {d.catalog.prev}
                </Link>
              )}
              <span>{fmt(d.catalog.page, { p: page.page })}</span>
              {page.page < pages && (
                <Link className="btn btn-quiet" href={pageHref(page.page + 1)}>
                  {d.catalog.next}
                </Link>
              )}
            </nav>
          )}
        </>
      )}
    </>
  );
}

function Select({
  name,
  label,
  any,
  value,
  options,
}: {
  name: string;
  label: string;
  any?: string;
  value?: string;
  options: [string, string][];
}) {
  return (
    <label className={styles.field}>
      <span>{label}</span>
      <select name={name} defaultValue={value ?? ""}>
        {any !== undefined && <option value="">{any}</option>}
        {options.map(([v, l]) => (
          <option key={v} value={v}>
            {l}
          </option>
        ))}
      </select>
    </label>
  );
}
