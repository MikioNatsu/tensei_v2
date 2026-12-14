import type { Metadata } from "next";
import { QuestBoard } from "@/components/QuestBoard";
import { getDict } from "@/lib/dict";
import styles from "@/components/QuestBoard.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.quests.title, description: d.quests.lead, robots: { index: false } };
}

export default async function Quests() {
  const d = await getDict();
  return (
    <main className="page">
      <header className={styles.pageHead}>
        <h1>{d.quests.title}</h1>
        <p>{d.quests.lead}</p>
      </header>
      <QuestBoard />
    </main>
  );
}
