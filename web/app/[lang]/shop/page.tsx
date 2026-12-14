import type { Metadata } from "next";
import { ItemShop } from "@/components/ItemShop";
import { getDict } from "@/lib/dict";
import styles from "@/components/Wardrobe.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.avatar.shop, description: d.avatar.shopLead };
}

export default async function ShopPage() {
  const d = await getDict();
  return (
    <main className="page">
      <header className={styles.pageHead}>
        <div>
          <h1>{d.avatar.shop}</h1>
          <p>{d.avatar.shopLead}</p>
        </div>
      </header>
      <ItemShop />
    </main>
  );
}
