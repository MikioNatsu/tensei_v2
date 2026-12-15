import type { Metadata } from "next";
import { SignedIn } from "@/components/admin/Fadmin";
import styles from "@/components/admin/admin.module.css";
import { getDict } from "@/lib/dict";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return {
    title: { default: d.nav.studio, template: "%s | Tensei" },
    robots: { index: false, follow: false },
  };
}

export default function StudioLayout({ children }: LayoutProps<"/[lang]/fadmin">) {
  return (
    <main className="page">
      <SignedIn>
        <div className={styles.main}>{children}</div>
      </SignedIn>
    </main>
  );
}
