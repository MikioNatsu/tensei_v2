import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import { StudioFollow } from "@/components/Follow";
import { PosterArt } from "@/components/Poster";
import { getStudio } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title } from "@/lib/i18n";
import { StudioAvatar } from "../Avatar";
import styles from "../studios.module.css";

export async function generateMetadata({ params }: PageProps<"/[lang]/studios/[slug]">): Promise<Metadata> {
  const { slug } = await params;
  const s = await getStudio(slug).catch(() => null);
  if (!s) return {};
  return { title: s.name, description: s.description.slice(0, 160) || undefined };
}

export default function StudioPage({ params }: PageProps<"/[lang]/studios/[slug]">) {
  return (
    <main className={`page ${styles.studios}`}>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Studio params={params} />
      </Suspense>
    </main>
  );
}

async function Studio({ params }: { params: PageProps<"/[lang]/studios/[slug]">["params"] }) {
  const { slug } = await params;
  const [s, d] = await Promise.all([getStudio(slug), getDict()]);
  if (!s) notFound();
  return (
    <>
      <Link href="/studios" className={`btn btn-quiet ${styles.back}`}>
        {d.studios.all}
      </Link>
      <header className={styles.profile}>
        <StudioAvatar name={s.name} url={s.avatar_url} big />
        <div className={styles.head}>
          <h1 className={styles.title}>
            {s.name}
            {s.verified && (
              <span className={styles.badge} title={d.studios.verified}>
                {" "}
                ✓<span className="sr-only">{d.studios.verified}</span>
              </span>
            )}
          </h1>
          <StudioFollow id={s.id} followers={s.followers} />
        </div>
      </header>
      {s.description && <p className={styles.about}>{s.description}</p>}
      <section aria-labelledby="dubbed" className={styles.head}>
        <h2 id="dubbed">{d.studios.dubbed}</h2>
        {s.anime.length === 0 ? (
          <p className={styles.note}>{d.studios.noAnime}</p>
        ) : (
          <ul className={styles.anime}>
            {s.anime.map((a) => {
              const name = title(a, d.lang);
              return (
                <li key={a.id}>
                  <Link href={`/anime/${a.slug}`} className={styles.show}>
                    <span className={styles.poster}>
                      <PosterArt id={a.id} url={a.poster_url} title={name} />
                    </span>
                    <span className={styles.showTitle}>{name}</span>
                    <span className={styles.meta}>
                      {fmt(d.studios.episodes, { n: a.episodes })} · {fmt(d.studios.last, { n: a.last_number })}
                    </span>
                  </Link>
                </li>
              );
            })}
          </ul>
        )}
      </section>
    </>
  );
}
