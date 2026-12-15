import type { Metadata } from "next";
import { Studios } from "@/components/admin/Studios";
import { SectionGuard } from "@/components/admin/Shell";
import { adminDicts } from "@/lib/admin-i18n";
import { getDict } from "@/lib/dict";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: adminDicts[d.lang].nav.studios };
}

export default function Page() {
  return (
    <SectionGuard section="studios">
      <Studios />
    </SectionGuard>
  );
}
