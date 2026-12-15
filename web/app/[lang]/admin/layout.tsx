import type { Metadata } from "next";
import { Suspense } from "react";
import { AdminGate, AdminNav } from "@/components/admin/Shell";
import styles from "@/components/admin/admin.module.css";
import { getDict } from "@/lib/dict";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return {
    title: { default: d.nav.admin, template: "%s | Tensei" },
    robots: { index: false, follow: false },
  };
}

export default function AdminLayout({ children }: LayoutProps<"/[lang]/admin">) {
  return (
    <main className="page">
      <AdminGate>
        <div className={styles.shell}>
          <Suspense fallback={<div className={`panel ${styles.navSlot}`} aria-hidden />}>
            <AdminNav />
          </Suspense>
          <div className={styles.main}>{children}</div>
        </div>
      </AdminGate>
    </main>
  );
}
