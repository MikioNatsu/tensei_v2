import type { Metadata } from "next";
import { connection } from "next/server";
import { Suspense } from "react";
import { City } from "@/components/city/City";
import styles from "@/components/city/City.module.css";
import { latestEpisodes } from "@/lib/api";
import { getDict } from "@/lib/dict";
import { fmt, title } from "@/lib/i18n";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.city.title, description: d.city.lead };
}

export default function CityPage() {
  return (
    <Suspense fallback={<div className={styles.city} aria-hidden />}>
      <CityWithBillboard />
    </Suspense>
  );
}

/** The cinema billboard shows what came out today (Tashkent time). */
async function CityWithBillboard() {
  await connection();
  const d = await getDict();
  const today = tashkentDay(new Date());
  const latest = await latestEpisodes().catch(() => []);
  const fresh = latest.filter((e) => e.released_at && tashkentDay(new Date(e.released_at)) === today);
  let billboard = d.city.billboardNone;
  if (fresh.length === 1) billboard = fmt(d.city.billboardTitle, { t: title(fresh[0], d.lang).toUpperCase() });
  else if (fresh.length > 1) billboard = fmt(d.city.billboard, { n: fresh.length });
  return <City billboard={billboard} />;
}

function tashkentDay(t: Date): string {
  return new Date(t.getTime() + 5 * 3600 * 1000).toISOString().slice(0, 10);
}
