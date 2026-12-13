import Link from "next/link";
import { getDict } from "@/lib/dict";
import styles from "./status.module.css";

export default async function NotFound() {
  const d = await getDict();
  return (
    <main className={`page ${styles.status}`}>
      <p className={styles.code} aria-hidden>
        404
      </p>
      <h1>{d.common.notFound}</h1>
      <Link href="/" className="btn">
        {d.common.home}
      </Link>
    </main>
  );
}
