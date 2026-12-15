import { Suspense } from "react";
import { AnimeEditor } from "@/components/admin/AnimeEditor";
import { SectionGuard } from "@/components/admin/Shell";

export default function Page({ params }: PageProps<"/[lang]/admin/catalog/[id]">) {
  return (
    <SectionGuard section="catalog">
      <Suspense fallback={null}>
        <Content params={params} />
      </Suspense>
    </SectionGuard>
  );
}

async function Content({ params }: { params: PageProps<"/[lang]/admin/catalog/[id]">["params"] }) {
  const { id } = await params;
  const n = Number(id);
  return <AnimeEditor id={Number.isInteger(n) && n > 0 ? n : 0} />;
}
