"use client";
import Link from "next/link";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import {
  can,
  type LedgerRow,
  type Paged,
  qs,
  type Role,
  type UserDetail,
  type UserRow,
  useLoad,
  userName,
} from "@/lib/admin";
import { fmt, som } from "@/lib/i18n";
import { useDict } from "../providers";
import { AuditTable } from "./Audit";
import { PaymentsTable } from "./Payments";
import { useSession } from "./Shell";
import { Badge, ErrorBox, Field, Loading, Pager, Tile, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

const ROLES: Role[] = ["user", "uploader", "moderator", "admin", "owner"];

export function UserList() {
  const a = useAdminDict();
  const f = useFormat();
  const [draft, setDraft] = useState("");
  const [q, setQ] = useState("");
  const [role, setRole] = useState("");
  const [banned, setBanned] = useState(false);
  const [page, setPage] = useState(1);
  const list = useLoad<Paged<UserRow>>(`/admin/users${qs({ q, role, banned, page })}`);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.users}</h1>
      </div>
      <form
        className={s.toolbar}
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          setQ(draft.trim());
          setPage(1);
        }}
      >
        <label className={`${s.field} ${s.grow}`}>
          <span className="sr-only">{a.common.search}</span>
          <input value={draft} onChange={(e) => setDraft(e.target.value)} placeholder={a.users.searchPh} />
        </label>
        <Field label={a.users.role}>
          <select
            value={role}
            onChange={(e) => {
              setRole(e.target.value);
              setPage(1);
            }}
          >
            <option value="">{a.common.all}</option>
            {ROLES.map((r) => (
              <option key={r} value={r}>
                {a.roles[r]}
              </option>
            ))}
          </select>
        </Field>
        <label className={s.check}>
          <input
            type="checkbox"
            checked={banned}
            onChange={(e) => {
              setBanned(e.target.checked);
              setPage(1);
            }}
          />
          {a.users.bannedOnly}
        </label>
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
            <div className={s.scroll}>
              <table className={s.table}>
                <thead>
                  <tr>
                    <th>ID</th>
                    <th>{a.pay.user}</th>
                    <th>{a.users.role}</th>
                    <th className={s.num}>{a.users.level}</th>
                    <th>{a.users.joined}</th>
                    <th>{a.users.lastSeen}</th>
                  </tr>
                </thead>
                <tbody>
                  {list.data.items.map((u) => (
                    <tr key={u.id}>
                      <td className={s.muted}>{u.id}</td>
                      <td>
                        <Link href={`/admin/users/${u.id}`}>{userName(u)}</Link>{" "}
                        {u.banned_at && <Badge tone="sakura">{a.users.banned}</Badge>}
                      </td>
                      <td>
                        {u.role === "user" ? (
                          <span className={s.muted}>{a.roles.user}</span>
                        ) : (
                          <Badge tone="cyan">{a.roles[u.role]}</Badge>
                        )}
                      </td>
                      <td className={s.num}>{u.level}</td>
                      <td>{f.date(u.created_at)}</td>
                      <td>{f.dateTime(u.last_seen_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <Pager page={list.data.page} total={list.data.total} limit={list.data.limit} onPage={setPage} />
        </section>
      )}
    </>
  );
}

export function UserView({ id }: { id: number }) {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const { role } = useSession();
  const user = useLoad<UserDetail>(id ? `/admin/users/${id}` : null);

  if (!id) return <p className={s.error}>{a.errors.not_found}</p>;
  if (user.error && !user.data) return <ErrorBox error={user.error} onRetry={user.reload} />;
  if (!user.data) return <Loading />;
  const x = user.data;
  const u = x.user;
  const sub = x.subscription;

  return (
    <>
      <div className={s.head}>
        <div>
          <Link href="/admin/users" className={s.sub}>
            ← {a.users.back}
          </Link>
          <h1>{userName(u)}</h1>
          <span className={s.row}>
            <span className={s.muted}>
              ID {u.id} · {a.users.telegram} {u.tg_id} · {a.users.level} {u.level}
            </span>
            {u.role !== "user" && <Badge tone="cyan">{a.roles[u.role] ?? u.role}</Badge>}
            {u.founder && <Badge tone="amber">{a.users.founder}</Badge>}
            {u.banned_at && <Badge tone="sakura">{a.users.banned}</Badge>}
            {u.bot_blocked_at && <Badge>{a.users.botBlocked}</Badge>}
          </span>
        </div>
      </div>
      {u.banned_at && (
        <p className={s.error}>
          {a.users.banned}: {f.dateTime(u.banned_at)}
          {u.ban_reason && ` · ${u.ban_reason}`}
        </p>
      )}

      <dl className={s.tiles}>
        <Tile label={a.users.neon} value={f.n(x.wallet.neon)} tone="neon" />
        <Tile label={a.users.crystals} value={f.n(x.wallet.crystals)} tone="crystal" />
        <Tile label={a.users.shards} value={f.n(x.wallet.shards)} tone="premium" />
        <Tile
          label={a.users.energy}
          value={x.energy.unlimited ? a.users.unlimited : `${x.energy.current} / ${x.energy.max}`}
          tone="mint"
        />
        <Tile
          label={a.users.subscription}
          value={a.users.tiers[sub.tier] ?? sub.tier}
          tone={sub.tier === "vip" ? "amber" : sub.tier === "premium" ? "premium" : undefined}
        />
      </dl>
      {sub.until && <p className={s.hint}>{fmt(a.users.until, { t: f.dateTime(sub.until) })}</p>}

      <section className={`panel ${s.box}`}>
        <h2>{a.users.counts}</h2>
        <dl className={s.tiles}>
          <Tile label={a.users.started} value={f.n(x.counts.started)} />
          <Tile label={a.users.completed} value={f.n(x.counts.completed)} />
          <Tile label={a.users.items} value={f.n(x.counts.items)} />
          <Tile label={a.users.invited} value={f.n(x.counts.invited)} />
          <Tile label={a.users.qualified} value={f.n(x.counts.qualified)} />
          <Tile label={a.users.guestsLinked} value={f.n(x.counts.guests)} />
        </dl>
        <p className={s.hint}>
          {a.users.joined}: {f.dateTime(u.created_at)} · {a.users.lastSeen}: {f.dateTime(u.last_seen_at)}
        </p>
      </section>

      <div className={s.twoCol}>
        {can.moderate(role) && <BanBox id={u.id} banned={!!u.banned_at} onDone={user.reload} />}
        {can.economy(role) && <GrantBox id={u.id} money={can.money(role)} onDone={user.reload} />}
        {can.economy(role) && <ItemBox id={u.id} onDone={user.reload} />}
        {can.money(role) && <SubBox id={u.id} onDone={user.reload} />}
        {can.roles(role) && u.role !== "owner" && <RoleBox id={u.id} current={u.role} onDone={user.reload} />}
      </div>

      {(x.studios.length > 0 || x.items.length > 0) && (
        <div className={s.twoCol}>
          {x.studios.length > 0 && (
            <section className={`panel ${s.box}`}>
              <h2>{a.users.studios}</h2>
              <ul>
                {x.studios.map((st) => (
                  <li key={st.id}>
                    <Link href={`/fadmin/${st.id}`}>{st.name}</Link> · {a.studios.roles[st.role] ?? st.role}
                  </li>
                ))}
              </ul>
            </section>
          )}
          {x.items.length > 0 && (
            <section className={`panel ${s.box}`}>
              <h2>{a.users.items}</h2>
              <div className={s.chips}>
                {x.items.map((k) => (
                  <span key={k} className={s.mono}>
                    {k}
                  </span>
                ))}
              </div>
            </section>
          )}
        </div>
      )}

      {x.subscriptions.length > 0 && (
        <section className={`panel ${s.box}`}>
          <h2>{a.users.subscriptions}</h2>
          <div className={s.scroll}>
            <table className={s.table}>
              <thead>
                <tr>
                  <th>{a.users.subscription}</th>
                  <th className={s.num}>{a.users.days}</th>
                  <th>{a.common.from}</th>
                  <th>{a.common.to}</th>
                  <th>{a.shop.source}</th>
                </tr>
              </thead>
              <tbody>
                {x.subscriptions.map((sb) => (
                  <tr key={sb.id}>
                    <td>{a.users.tiers[sb.tier] ?? sb.tier}</td>
                    <td className={s.num}>{sb.days}</td>
                    <td>{f.dateTime(sb.starts_at)}</td>
                    <td>{f.dateTime(sb.ends_at)}</td>
                    <td>{sb.source}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {x.payments && x.payments.length > 0 && (
        <section className={`panel ${s.box}`}>
          <h2>{a.users.payments}</h2>
          <PaymentsTable items={x.payments} showUser={false} onChanged={user.reload} />
          <p className={s.hint}>
            {a.pay.revenue}:{" "}
            {som(
              x.payments.filter((p) => p.status === "paid").reduce((sum, p) => sum + p.amount_som, 0),
              d,
            )}
          </p>
        </section>
      )}

      <Ledger id={u.id} key={`ledger-${u.id}`} />

      {x.audit.length > 0 && (
        <section className={`panel ${s.box}`}>
          <h2>{a.users.audit}</h2>
          <AuditTable items={x.audit} />
        </section>
      )}
    </>
  );
}

function Ledger({ id }: { id: number }) {
  const a = useAdminDict();
  const f = useFormat();
  const [before, setBefore] = useState<number | null>(null);
  const [older, setOlder] = useState<LedgerRow[]>([]);
  const page = useLoad<{ items: LedgerRow[] }>(`/admin/users/${id}/ledger${qs({ before })}`);
  // While the next page loads the previous answer is still there: skip rows
  // already shown.
  const seen = new Set<number>();
  const rows = [...(before === null ? [] : older), ...(page.data?.items ?? [])].filter(
    (r) => !seen.has(r.id) && !!seen.add(r.id),
  );
  const last = rows.at(-1);

  return (
    <section className={`panel ${s.box}`}>
      <h2>{a.users.ledger}</h2>
      <ErrorBox error={page.error} onRetry={page.reload} />
      {rows.length === 0 && !page.loading ? (
        <p className={s.muted}>{a.common.empty}</p>
      ) : (
        <div className={s.scroll}>
          <table className={s.table}>
            <thead>
              <tr>
                <th>{a.pay.when}</th>
                <th>{a.users.currency}</th>
                <th className={s.num}>±</th>
                <th className={s.num}>=</th>
                <th>{a.common.reason}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.id}>
                  <td>{f.dateTime(r.created_at)}</td>
                  <td>{r.currency}</td>
                  <td className={s.num} style={{ color: r.delta < 0 ? "var(--sakura)" : "var(--mint)" }}>
                    {r.delta > 0 ? "+" : ""}
                    {f.n(r.delta)}
                  </td>
                  <td className={s.num}>{f.n(r.balance_after)}</td>
                  <td>
                    {r.reason}
                    {r.ref_id && (
                      <span className={s.muted}>
                        {" "}
                        · {r.ref_type}:{r.ref_id}
                      </span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {page.data && page.data.items.length >= 50 && last && (
        <button
          type="button"
          className={`btn btn-quiet ${s.small}`}
          disabled={page.loading}
          onClick={() => {
            setOlder(rows);
            setBefore(last.id);
          }}
        >
          {a.common.older}
        </button>
      )}
    </section>
  );
}

function BanBox({ id, banned, onDone }: { id: number; banned: boolean; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [reason, setReason] = useState("");
  return (
    <form
      className={`panel ${s.box}`}
      onSubmit={async (e) => {
        e.preventDefault();
        const ok = await act.run(() =>
          banned
            ? api(`/admin/users/${id}/ban`, { method: "DELETE" })
            : api(`/admin/users/${id}/ban`, { method: "POST", body: { reason } }),
        );
        if (ok) {
          setReason("");
          onDone();
        }
      }}
    >
      <h3>{banned ? a.users.unban : a.users.ban}</h3>
      {!banned && (
        <Field label={a.users.banReason}>
          <input required value={reason} onChange={(e) => setReason(e.target.value)} maxLength={300} />
        </Field>
      )}
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className={banned ? "btn btn-energy" : "btn"} disabled={act.busy}>
          {banned ? a.users.unban : a.users.ban}
        </button>
        {act.done && <span className={s.ok}>{a.users.done}</span>}
      </div>
    </form>
  );
}

function GrantBox({ id, money, onDone }: { id: number; money: boolean; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [currency, setCurrency] = useState("neon");
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");
  return (
    <form
      className={`panel ${s.box}`}
      onSubmit={async (e) => {
        e.preventDefault();
        const ok = await act.run(() =>
          api(`/admin/users/${id}/grant`, { method: "POST", body: { currency, amount: Number(amount), note } }),
        );
        if (ok) {
          setAmount("");
          setNote("");
          onDone();
        }
      }}
    >
      <h3>{a.users.grant}</h3>
      <div className={s.grid2}>
        <Field label={a.users.currency}>
          <select value={currency} onChange={(e) => setCurrency(e.target.value)}>
            <option value="neon">{a.users.neon}</option>
            {money && <option value="crystal">{a.users.crystals}</option>}
            <option value="shard">{a.users.shards}</option>
            <option value="energy">{a.users.energy}</option>
          </select>
        </Field>
        <Field label={a.users.amount}>
          <input type="number" required step={1} value={amount} onChange={(e) => setAmount(e.target.value)} />
        </Field>
      </div>
      <Field label={a.common.note}>
        <input required maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} />
      </Field>
      <p className={s.hint}>{a.users.grantHint}</p>
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn btn-neon" disabled={act.busy}>
          {a.users.give}
        </button>
        {act.done && <span className={s.ok}>{a.users.done}</span>}
      </div>
    </form>
  );
}

function ItemBox({ id, onDone }: { id: number; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [key, setKey] = useState("");
  return (
    <form
      className={`panel ${s.box}`}
      onSubmit={async (e) => {
        e.preventDefault();
        if (await act.run(() => api(`/admin/users/${id}/items`, { method: "POST", body: { key: key.trim() } }))) {
          setKey("");
          onDone();
        }
      }}
    >
      <h3>{a.users.giveItem}</h3>
      <Field label={a.users.itemKey}>
        <input required value={key} onChange={(e) => setKey(e.target.value)} placeholder="acc_headphones" />
      </Field>
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn btn-quiet" disabled={act.busy}>
          {a.users.give}
        </button>
        {act.done && <span className={s.ok}>{a.users.done}</span>}
      </div>
    </form>
  );
}

function SubBox({ id, onDone }: { id: number; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [tier, setTier] = useState("premium");
  const [days, setDays] = useState("30");
  const [note, setNote] = useState("");
  return (
    <form
      className={`panel ${s.box}`}
      onSubmit={async (e) => {
        e.preventDefault();
        const ok = await act.run(() =>
          api(`/admin/users/${id}/subscription`, { method: "POST", body: { tier, days: Number(days), note } }),
        );
        if (ok) {
          setNote("");
          onDone();
        }
      }}
    >
      <h3>{a.users.giveSub}</h3>
      <div className={s.grid2}>
        <Field label={a.users.subscription}>
          <select value={tier} onChange={(e) => setTier(e.target.value)}>
            <option value="premium">Premium</option>
            <option value="vip">VIP</option>
          </select>
        </Field>
        <Field label={a.users.days}>
          <input type="number" min={1} required value={days} onChange={(e) => setDays(e.target.value)} />
        </Field>
      </div>
      <Field label={a.common.note}>
        <input required maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} />
      </Field>
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn btn-vip" disabled={act.busy}>
          {a.users.give}
        </button>
        {act.done && <span className={s.ok}>{a.users.done}</span>}
      </div>
    </form>
  );
}

function RoleBox({ id, current, onDone }: { id: number; current: Role; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [role, setRole] = useState<Role>(current);
  return (
    <form
      className={`panel ${s.box}`}
      onSubmit={async (e) => {
        e.preventDefault();
        if (await act.run(() => api(`/admin/users/${id}/role`, { method: "PUT", body: { role } }))) onDone();
      }}
    >
      <h3>{a.users.setRole}</h3>
      <Field label={a.users.role}>
        <select value={role} onChange={(e) => setRole(e.target.value as Role)}>
          {ROLES.filter((r) => r !== "owner").map((r) => (
            <option key={r} value={r}>
              {a.roles[r]}
            </option>
          ))}
        </select>
      </Field>
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn btn-quiet" disabled={act.busy || role === current}>
          {a.common.save}
        </button>
        {act.done && <span className={s.ok}>{a.common.saved}</span>}
      </div>
    </form>
  );
}
