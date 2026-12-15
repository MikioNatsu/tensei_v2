"use client";
import Link from "next/link";
import { useState } from "react";
import { useAdminDict } from "@/lib/admin-i18n";
import { type AuditEntry, qs, useLoad } from "@/lib/admin";
import { ErrorBox, Field, JsonText, Loading, useFormat } from "./ui";
import s from "./admin.module.css";

const PAGE = 100;

/** Where an audit target lives in the panel, if anywhere. */
function targetHref(t: string, id: string): string | null {
  if (t === "user") return `/admin/users/${id}`;
  if (t === "anime") return `/admin/catalog/${id}`;
  if (t === "fandub") return `/fadmin/${id}`;
  return null;
}

export function AuditTable({ items }: { items: AuditEntry[] }) {
  const a = useAdminDict();
  const f = useFormat();
  return (
    <div className={s.scroll}>
      <table className={s.table}>
        <thead>
          <tr>
            <th>{a.audit.when}</th>
            <th>{a.audit.actor}</th>
            <th>{a.audit.action}</th>
            <th>{a.audit.target}</th>
            <th>{a.audit.details}</th>
          </tr>
        </thead>
        <tbody>
          {items.map((e) => {
            const href = targetHref(e.target_type, e.target_id);
            return (
              <tr key={e.id}>
                <td>{f.dateTime(e.created_at)}</td>
                <td>
                  {e.actor_id ? (
                    <Link href={`/admin/users/${e.actor_id}`}>
                      {e.actor_name || (e.actor_username ? `@${e.actor_username}` : `#${e.actor_id}`)}
                    </Link>
                  ) : (
                    <span className={s.muted}>{a.audit.system}</span>
                  )}
                </td>
                <td className={s.mono}>{e.action}</td>
                <td>
                  {href ? (
                    <Link href={href}>
                      {e.target_type} #{e.target_id}
                    </Link>
                  ) : (
                    <span className={s.mono}>
                      {e.target_type} {e.target_id}
                    </span>
                  )}
                </td>
                <td>
                  <JsonText value={e.payload} />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

type Filters = { actor: string; action: string; target_type: string; target_id: string };

export function AuditLog() {
  const a = useAdminDict();
  const empty: Filters = { actor: "", action: "", target_type: "", target_id: "" };
  const [draft, setDraft] = useState<Filters>(empty);
  const [filters, setFilters] = useState<Filters>(empty);
  const [before, setBefore] = useState<number | null>(null);
  const [older, setOlder] = useState<AuditEntry[]>([]);
  const list = useLoad<{ items: AuditEntry[] }>(`/admin/audit${qs({ ...filters, before, limit: PAGE })}`);
  const seen = new Set<number>();
  const rows = [...(before === null ? [] : older), ...(list.data?.items ?? [])].filter(
    (r) => !seen.has(r.id) && !!seen.add(r.id),
  );
  const last = rows.at(-1);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.audit}</h1>
      </div>
      <form
        className={s.toolbar}
        onSubmit={(e) => {
          e.preventDefault();
          setFilters({
            actor: draft.actor.trim(),
            action: draft.action.trim(),
            target_type: draft.target_type.trim(),
            target_id: draft.target_id.trim(),
          });
          setBefore(null);
          setOlder([]);
        }}
      >
        <Field label={a.audit.actor}>
          <input
            inputMode="numeric"
            value={draft.actor}
            onChange={(e) => setDraft({ ...draft, actor: e.target.value })}
          />
        </Field>
        <Field label={a.audit.action}>
          <input
            value={draft.action}
            onChange={(e) => setDraft({ ...draft, action: e.target.value })}
            placeholder="user.grant"
          />
        </Field>
        <Field label={a.audit.targetType}>
          <input
            value={draft.target_type}
            onChange={(e) => setDraft({ ...draft, target_type: e.target.value })}
            placeholder="user"
          />
        </Field>
        <Field label={a.audit.targetId}>
          <input value={draft.target_id} onChange={(e) => setDraft({ ...draft, target_id: e.target.value })} />
        </Field>
        <button type="submit" className="btn btn-quiet">
          {a.common.search}
        </button>
      </form>
      <ErrorBox error={list.error} onRetry={list.reload} />
      {!list.data && list.loading && <Loading />}
      {list.data && (
        <section className={`panel ${s.box}`}>
          {rows.length === 0 ? <p className={s.muted}>{a.common.empty}</p> : <AuditTable items={rows} />}
          {list.data.items.length >= PAGE && last && (
            <button
              type="button"
              className={`btn btn-quiet ${s.small}`}
              disabled={list.loading}
              onClick={() => {
                setOlder(rows);
                setBefore(last.id);
              }}
            >
              {a.common.older}
            </button>
          )}
        </section>
      )}
    </>
  );
}
