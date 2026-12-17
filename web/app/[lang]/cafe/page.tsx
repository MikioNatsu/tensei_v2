import type { Metadata } from "next";
import { Cafe } from "@/components/Cafe";
import { getDict } from "@/lib/dict";
import styles from "@/components/Cafe.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.cafe.title, description: d.cafe.lead, robots: { index: false } };
}

export default async function CafePage() {
  const d = await getDict();
  return (
    <main className="page">
      <header className={styles.pageHead}>
        <h1>{d.cafe.title}</h1>
        <p>{d.cafe.lead}</p>
      </header>
      <Cafe />
    </main>
  );
}
