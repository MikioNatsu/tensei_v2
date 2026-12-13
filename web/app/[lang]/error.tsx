"use client";

import { useDict } from "@/components/providers";
import styles from "./status.module.css";

export default function Error({ retry }: { error: unknown; retry: () => void }) {
  const d = useDict();
  return (
    <main className={`page ${styles.status}`}>
      <h1>{d.common.error}</h1>
      <button type="button" className="btn" onClick={retry}>
        {d.common.retry}
      </button>
    </main>
  );
}
