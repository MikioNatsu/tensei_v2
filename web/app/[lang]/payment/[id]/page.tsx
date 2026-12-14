import type { Metadata } from "next";
import { Suspense } from "react";
import { PaymentStatus } from "@/components/PaymentStatus";
import { getDict } from "@/lib/dict";
import styles from "@/components/PaymentStatus.module.css";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: d.payment.title, robots: { index: false } };
}

export default function PaymentPage({ params }: PageProps<"/[lang]/payment/[id]">) {
  return (
    <main className={`page ${styles.page}`}>
      <Suspense fallback={<div className={styles.card} aria-hidden />}>
        <Content params={params} />
      </Suspense>
    </main>
  );
}

async function Content({ params }: { params: PageProps<"/[lang]/payment/[id]">["params"] }) {
  const { id } = await params;
  const n = Number(id);
  return <PaymentStatus id={Number.isInteger(n) && n > 0 ? n : 0} />;
}
