import { notFound } from "next/navigation";

// Unknown paths render app/[lang]/not-found.tsx inside the site layout.
export default function CatchAll() {
  notFound();
}
