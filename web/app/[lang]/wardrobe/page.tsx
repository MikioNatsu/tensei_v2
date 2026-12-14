import type { Metadata } from "next";
import Link from "next/link";
import { Wardrobe } from "@/components/Wardrobe";
import { getDict } from "@/lib/dict";
import styles from "@/components/Wardrobe.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.avatar.wardrobe, description: d.avatar.wardrobeLead, robots: { index: false } };
}

export default async function WardrobePage() {
  const d = await getDict();
  return (
    <main className="page">
      <header className={styles.pageHead}>
        <div>
          <h1>{d.avatar.wardrobe}</h1>
          <p>{d.avatar.wardrobeLead}</p>
        </div>
        <Link href="/shop" className="btn btn-quiet">
          {d.avatar.toShop}
        </Link>
      </header>
      <Wardrobe />
    </main>
  );
}
