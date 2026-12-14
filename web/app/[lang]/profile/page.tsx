import type { Metadata } from "next";
import { ProfileSheet } from "@/components/ProfileSheet";
import { getDict } from "@/lib/dict";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.profile.title, robots: { index: false } };
}

export default function ProfilePage() {
  return (
    <main className="page">
      <ProfileSheet />
    </main>
  );
}
