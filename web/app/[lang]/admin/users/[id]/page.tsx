import { Suspense } from "react";
import { UserView } from "@/components/admin/Users";
import { SectionGuard } from "@/components/admin/Shell";

export default function Page({ params }: PageProps<"/[lang]/admin/users/[id]">) {
  return (
    <SectionGuard section="users">
      <Suspense fallback={null}>
        <Content params={params} />
      </Suspense>
    </SectionGuard>
  );
}

async function Content({ params }: { params: PageProps<"/[lang]/admin/users/[id]">["params"] }) {
  const { id } = await params;
  const n = Number(id);
  return <UserView id={Number.isInteger(n) && n > 0 ? n : 0} />;
}
