import type { Metadata } from "next";
import { connection } from "next/server";
import { Suspense } from "react";
import { Shop } from "@/components/Shop";
import { getPlans } from "@/lib/api";
import { getDict } from "@/lib/dict";
import styles from "@/components/Shop.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.shop.title, description: d.shop.lead };
}

export default async function Premium() {
  const d = await getDict();
  return (
    <main className={`page ${styles.page}`}>
      <header className={styles.head}>
        <h1>{d.shop.title}</h1>
        <p>{d.shop.lead}</p>
      </header>
      <Suspense fallback={<div className={styles.skeleton} aria-hidden />}>
        <Plans />
      </Suspense>
    </main>
  );
}

async function Plans() {
  await connection();
  const [d, plans] = await Promise.all([getDict(), getPlans().catch(() => null)]);
  if (!plans) return <p>{d.common.error}</p>;
  return <Shop plans={plans} />;
}
