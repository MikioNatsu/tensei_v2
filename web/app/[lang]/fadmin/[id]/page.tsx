import { Suspense } from "react";
import { StudioView } from "@/components/admin/Fadmin";

export default function Page({ params }: PageProps<"/[lang]/fadmin/[id]">) {
  return (
    <Suspense fallback={null}>
      <Content params={params} />
    </Suspense>
  );
}

async function Content({ params }: { params: PageProps<"/[lang]/fadmin/[id]">["params"] }) {
  const { id } = await params;
  const n = Number(id);
  return <StudioView id={Number.isInteger(n) && n > 0 ? n : 0} />;
}
