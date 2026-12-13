import Link from "next/link";
import type { CSSProperties } from "react";
import styles from "./Poster.module.css";

/**
 * Poster art, or a generated cover (hue from the id, title initial) while the
 * anime has none.
 */
export function PosterArt({ id, url, title }: { id: number; url: string; title: string }) {
  if (url) {
    // eslint-disable-next-line @next/next/no-img-element
    return <img src={url} alt="" className={styles.art} loading="lazy" />;
  }
  const hue = (id * 67) % 360;
  return (
    <span className={`${styles.art} ${styles.generated}`} style={{ "--hue": hue } as CSSProperties} aria-hidden>
      {title.slice(0, 1)}
    </span>
  );
}

export function PosterCard({
  href,
  id,
  posterUrl,
  title,
  sub,
  badge,
  badgeTone = "info",
}: {
  href: string;
  id: number;
  posterUrl: string;
  title: string;
  sub?: string;
  badge?: string;
  badgeTone?: "info" | "vip" | "score";
}) {
  return (
    <Link href={href} className={styles.card}>
      <span className={styles.frame}>
        <PosterArt id={id} url={posterUrl} title={title} />
        {badge && <span className={`${styles.badge} ${styles[badgeTone]}`}>{badge}</span>}
      </span>
      <span className={styles.title}>{title}</span>
      {sub && <span className={styles.sub}>{sub}</span>}
    </Link>
  );
}

export function Row({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className={styles.row} aria-label={title}>
      <h2 className={styles.rowTitle}>{title}</h2>
      <div className={styles.track}>{children}</div>
    </section>
  );
}
