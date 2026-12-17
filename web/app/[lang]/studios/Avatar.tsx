import styles from "./studios.module.css";

/** A studio's picture, or its first letter. */
export function StudioAvatar({ name, url, big }: { name: string; url: string; big?: boolean }) {
  return (
    <span className={`${styles.avatar} ${big ? styles.big : ""}`} aria-hidden>
      {url ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={url} alt="" loading="lazy" />
      ) : (
        name.slice(0, 1).toUpperCase()
      )}
    </span>
  );
}
