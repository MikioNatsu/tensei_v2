import type { Metadata } from "next";
import { SponsorClips } from "@/components/admin/Sponsor";
import { SectionGuard } from "@/components/admin/Shell";
import { adminDicts } from "@/lib/admin-i18n";
import { getDict } from "@/lib/dict";

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return { title: adminDicts[d.lang].nav.sponsor };
}

export default function Page() {
  return (
    <SectionGuard section="sponsor">
      <SponsorClips />
    </SectionGuard>
  );
}
