"use client";
import Link from "next/link";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { type Paged, type PaymentRow, type PaySummary, optNum, qs, useLoad, userName } from "@/lib/admin";
import { fmt, som } from "@/lib/i18n";
import { useDict } from "../providers";
import { Badge, ErrorBox, Field, Loading, Pager, Tile, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

const STATUSES = ["pending", "paid", "canceled", "expired", "failed"];

const tone = (st: string) =>
  st === "paid" ? "mint" : st === "pending" ? "amber" : st === "failed" ? "sakura" : undefined;

export function PaymentsTable({
  items,
  showUser,
  onChanged,
}: {
  items: PaymentRow[];
  showUser: boolean;
  onChanged: () => void;
}) {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const act = useAction();
  const [checking, setChecking] = useState<number | null>(null);

  return (
    <>
      <ErrorBox error={act.error} />
      <div className={s.scroll}>
        <table className={s.table}>
          <thead>
            <tr>
              <th>ID</th>
              {showUser && <th>{a.pay.user}</th>}
              <th>{a.pay.what}</th>
              <th className={s.num}>{a.pay.amount}</th>
              <th>{a.pay.status}</th>
              <th>{a.pay.when}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {items.map((p) => (
              <tr key={p.id}>
                <td className={s.muted}>
                  {p.id}
                  <div className={s.mono}>{p.order_id}</div>
                </td>
                {showUser && (
                  <td>
                    <Link href={`/admin/users/${p.user_id}`}>
                      {p.first_name !== undefined
                        ? userName({ username: p.username ?? null, first_name: p.first_name })
                        : `#${p.user_id}`}
                    </Link>
                  </td>
                )}
                <td>
                  {p.kind === "crystals" || p.crystals > 0
                    ? fmt(a.pay.crystalsN, { n: f.n(p.crystals) })
                    : fmt(a.pay.subN, { tier: a.users.tiers[p.tier] ?? p.tier, n: p.months })}
                  <div className={s.muted}>{p.plan_key}</div>
                </td>
                <td className={s.num}>{som(p.amount_som, d)}</td>
                <td>
                  <Badge tone={tone(p.status)}>{a.pay.statuses[p.status] ?? p.status}</Badge>
                </td>
                <td>
                  {f.dateTime(p.created_at)}
                  {p.paid_at && <div className={s.ok}>{f.dateTime(p.paid_at)}</div>}
                </td>
                <td>
                  {p.status === "pending" && (
                    <button
                      type="button"
                      className={`btn btn-quiet ${s.small}`}
                      disabled={act.busy && checking === p.id}
                      onClick={async () => {
                        setChecking(p.id);
                        if (await act.run(() => api(`/admin/payments/${p.id}/check`, { method: "POST" }))) onChanged();
                      }}
                    >
                      {a.pay.check}
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

export function Payments() {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const [status, setStatus] = useState("");
  const [userDraft, setUserDraft] = useState("");
  const [user, setUser] = useState<number | null>(null);
  const [page, setPage] = useState(1);
  const list = useLoad<Paged<PaymentRow> & { summary_30d: PaySummary }>(`/admin/payments${qs({ status, user, page })}`);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.payments}</h1>
      </div>
      {list.data && (
        <section className={`panel ${s.box}`}>
          <h2>{a.pay.summary}</h2>
          <dl className={s.tiles}>
            <Tile label={a.pay.revenue} value={som(list.data.summary_30d.som_period, d)} tone="neon" />
            <Tile label={a.pay.paidCount} value={f.n(list.data.summary_30d.paid_period)} tone="mint" />
            <Tile label={a.pay.pending} value={f.n(list.data.summary_30d.pending)} tone="amber" />
          </dl>
        </section>
      )}
      <form
        className={s.toolbar}
        onSubmit={(e) => {
          e.preventDefault();
          setUser(optNum(userDraft));
          setPage(1);
        }}
      >
        <Field label={a.pay.status}>
          <select
            value={status}
            onChange={(e) => {
              setStatus(e.target.value);
              setPage(1);
            }}
          >
            <option value="">{a.common.all}</option>
            {STATUSES.map((st) => (
              <option key={st} value={st}>
                {a.pay.statuses[st]}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.pay.userId}>
          <input inputMode="numeric" value={userDraft} onChange={(e) => setUserDraft(e.target.value)} />
        </Field>
        <button type="submit" className="btn btn-quiet">
          {a.common.search}
        </button>
      </form>
      <ErrorBox error={list.error} onRetry={list.reload} />
      {!list.data && list.loading && <Loading />}
      {list.data && (
        <section className={`panel ${s.box}`}>
          {list.data.items.length === 0 ? (
            <p className={s.muted}>{a.common.empty}</p>
          ) : (
            <PaymentsTable items={list.data.items} showUser onChanged={list.reload} />
          )}
          <Pager page={list.data.page} total={list.data.total} limit={list.data.limit} onPage={setPage} />
        </section>
      )}
    </>
  );
}
