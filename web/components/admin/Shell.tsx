"use client";
// The frame of /admin: checks that the visitor is staff, then shows the
// sections their role opens.
import Link from "next/link";
import { usePathname } from "next/navigation";
import { createContext, useContext } from "react";
import { useAdminDict } from "@/lib/admin-i18n";
import { type Section, type Session, useLoad } from "@/lib/admin";
import { LoginButton } from "../Hud";
import { useViewer } from "../providers";
import { ErrorBox, Loading } from "./ui";
import s from "./admin.module.css";

const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const v = useContext(SessionContext);
  if (!v) throw new Error("useSession outside AdminGate");
  return v;
}

export const sectionHref: Record<Section, string> = {
  dashboard: "/admin",
  catalog: "/admin/catalog",
  news: "/admin/news",
  users: "/admin/users",
  comments: "/admin/comments",
  payments: "/admin/payments",
  economy: "/admin/economy",
  quests: "/admin/quests",
  shop: "/admin/shop",
  sponsor: "/admin/sponsor",
  studios: "/admin/studios",
  audit: "/admin/audit",
};

/** Shows children only to signed-in staff; everyone else gets a short note. */
export function AdminGate({ children }: { children: React.ReactNode }) {
  const a = useAdminDict();
  const { me } = useViewer();
  const user = me?.user ?? null;
  const signedIn = user !== null;
  const staff = user !== null && user.role !== "user";
  const session = useLoad<Session>(staff ? "/admin/session" : null);

  if (me === null) return <Loading />;
  if (!signedIn) {
    return (
      <div className={s.center}>
        <p>{a.errors.login}</p>
        <LoginButton />
      </div>
    );
  }
  if (!staff || session.error?.status === 403) {
    return (
      <div className={s.center}>
        <p>{a.errors.notStaff}</p>
        <Link href="/" className="btn btn-quiet">
          {a.nav.site}
        </Link>
      </div>
    );
  }
  if (session.error) return <ErrorBox error={session.error} onRetry={session.reload} />;
  if (!session.data) return <Loading />;
  return <SessionContext value={session.data}>{children}</SessionContext>;
}

export function AdminNav() {
  const a = useAdminDict();
  const session = useSession();
  const path = usePathname();
  const active = (href: string) => (href === "/admin" ? path === href : path === href || path.startsWith(href + "/"));
  return (
    <nav className={`panel ${s.nav}`} aria-label={a.nav.title}>
      <div className={s.navTitle}>
        {a.nav.title}
        <small>{a.roles[session.role] ?? session.role}</small>
      </div>
      {session.sections.map((sec) => (
        <Link
          key={sec}
          href={sectionHref[sec]}
          className={s.navLink}
          aria-current={active(sectionHref[sec]) ? "page" : undefined}
        >
          {a.nav[sec]}
        </Link>
      ))}
      <Link href="/fadmin" className={s.navLink}>
        {a.nav.studio}
      </Link>
    </nav>
  );
}

/** Wraps a section's page: shows a note instead when the role lacks it. */
export function SectionGuard({ section, children }: { section: Section; children: React.ReactNode }) {
  const a = useAdminDict();
  const session = useSession();
  if (!session.sections.includes(section)) return <p className={s.error}>{a.errors.forbidden}</p>;
  return <>{children}</>;
}
