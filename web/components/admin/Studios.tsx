"use client";
import Link from "next/link";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { type Fandub, type Member, useLoad, userName } from "@/lib/admin";
import { Badge, Check, ErrorBox, Field, Loading, Modal, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

const ROLES = ["owner", "editor", "viewer"];

/**
 * Lists a studio's members and, when canEdit, adds, changes and removes them.
 * base is "/admin/fandubs/{id}" (staff) or "/studio/{id}" (the studio owner).
 */
export function Members({ base, canEdit }: { base: string; canEdit: boolean }) {
  const a = useAdminDict();
  const f = useFormat();
  const list = useLoad<{ items: Member[] }>(`${base}/members`);
  const act = useAction();
  const [user, setUser] = useState("");
  const [role, setRole] = useState("viewer");

  const setMember = async (who: string, r: string) => {
    if (await act.run(() => api(`${base}/members`, { method: "POST", body: { user: who, role: r } }))) {
      setUser("");
      list.reload();
    }
  };

  return (
    <div className={s.form}>
      <ErrorBox error={list.error ?? act.error} onRetry={list.error ? list.reload : undefined} />
      {!list.data && list.loading && <Loading />}
      {list.data && list.data.items.length === 0 && <p className={s.muted}>{a.common.empty}</p>}
      {list.data && list.data.items.length > 0 && (
        <div className={s.scroll}>
          <table className={s.table}>
            <thead>
              <tr>
                <th>{a.pay.user}</th>
                <th>{a.studios.role}</th>
                <th>{a.common.created}</th>
                {canEdit && <th />}
              </tr>
            </thead>
            <tbody>
              {list.data.items.map((m) => (
                <tr key={m.user_id}>
                  <td>
                    {userName(m)} <span className={s.muted}>#{m.user_id}</span>
                  </td>
                  <td>
                    {canEdit ? (
                      <select
                        className={s.input}
                        aria-label={a.studios.role}
                        value={m.role}
                        disabled={act.busy}
                        onChange={(e) => setMember(String(m.user_id), e.target.value)}
                      >
                        {ROLES.map((r) => (
                          <option key={r} value={r}>
                            {a.studios.roles[r]}
                          </option>
                        ))}
                      </select>
                    ) : (
                      (a.studios.roles[m.role] ?? m.role)
                    )}
                  </td>
                  <td>{f.date(m.created_at)}</td>
                  {canEdit && (
                    <td>
                      <button
                        type="button"
                        className={`btn btn-quiet ${s.small}`}
                        disabled={act.busy}
                        onClick={async () => {
                          if (!window.confirm(`${a.common.sure} ${userName(m)}`)) return;
                          if (await act.run(() => api(`${base}/members/${m.user_id}`, { method: "DELETE" })))
                            list.reload();
                        }}
                      >
                        {a.common.remove}
                      </button>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {canEdit && (
        <form
          className={s.toolbar}
          onSubmit={(e) => {
            e.preventDefault();
            setMember(user.trim(), role);
          }}
        >
          <Field label={a.studios.addMember}>
            <input required value={user} onChange={(e) => setUser(e.target.value)} placeholder={a.studios.userPh} />
          </Field>
          <Field label={a.studios.role}>
            <select value={role} onChange={(e) => setRole(e.target.value)}>
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {a.studios.roles[r]}
                </option>
              ))}
            </select>
          </Field>
          <button type="submit" className="btn btn-quiet" disabled={act.busy}>
            {a.common.create}
          </button>
        </form>
      )}
      {canEdit && <p className={s.hint}>{a.studios.roleHint}</p>}
    </div>
  );
}

export function Studios() {
  const a = useAdminDict();
  const list = useLoad<{ items: Fandub[] }>("/admin/fandubs");
  const [edit, setEdit] = useState<Fandub | "new" | null>(null);
  const [members, setMembers] = useState<Fandub | null>(null);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.studios}</h1>
        <button type="button" className="btn" onClick={() => setEdit("new")}>
          {a.studios.newStudio}
        </button>
      </div>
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
                    <th>{a.studios.name}</th>
                    <th className={s.num}>{a.studios.episodes}</th>
                    <th className={s.num}>{a.studios.members}</th>
                    <th>{a.common.actions}</th>
                  </tr>
                </thead>
                <tbody>
                  {list.data.items.map((fd) => (
                    <tr key={fd.id}>
                      <td>
                        <Link href={`/fadmin/${fd.id}`}>{fd.name}</Link>{" "}
                        <span className={s.row}>
                          <span className={s.mono}>{fd.slug}</span>
                          {fd.verified && <Badge tone="cyan">{a.studios.verified}</Badge>}
                          {fd.archived_at && <Badge tone="sakura">{a.studios.archived}</Badge>}
                        </span>
                      </td>
                      <td className={s.num}>{fd.episodes}</td>
                      <td className={s.num}>{fd.members}</td>
                      <td>
                        <div className={s.row}>
                          <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setMembers(fd)}>
                            {a.studios.members}
                          </button>
                          <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setEdit(fd)}>
                            {a.common.edit}
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}
      {edit && (
        <Modal title={edit === "new" ? a.studios.newStudio : edit.name} onClose={() => setEdit(null)}>
          <FandubForm
            initial={edit === "new" ? null : edit}
            onDone={() => {
              setEdit(null);
              list.reload();
            }}
          />
        </Modal>
      )}
      {members && (
        <Modal
          title={`${members.name}: ${a.studios.members}`}
          onClose={() => {
            setMembers(null);
            list.reload();
          }}
        >
          <Members base={`/admin/fandubs/${members.id}`} canEdit />
        </Modal>
      )}
    </>
  );
}

function FandubForm({ initial, onDone }: { initial: Fandub | null; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [x, setX] = useState(() => ({
    slug: initial?.slug ?? "",
    name: initial?.name ?? "",
    avatar_url: initial?.avatar_url ?? "",
    verified: initial?.verified ?? false,
    description: initial?.description ?? "",
    archived: !!initial?.archived_at,
  }));
  const set = (patch: Partial<typeof x>) => setX((v) => ({ ...v, ...patch }));
  return (
    <form
      className={s.form}
      onSubmit={async (e) => {
        e.preventDefault();
        const ok = await act.run(() =>
          api(initial ? `/admin/fandubs/${initial.id}` : "/admin/fandubs", {
            method: initial ? "PUT" : "POST",
            body: x,
          }),
        );
        if (ok) onDone();
      }}
    >
      <div className={s.grid2}>
        <Field label={a.studios.slug}>
          <input required value={x.slug} onChange={(e) => set({ slug: e.target.value })} />
        </Field>
        <Field label={a.studios.name}>
          <input required value={x.name} onChange={(e) => set({ name: e.target.value })} />
        </Field>
        <Field label={a.studios.avatar} wide>
          <input type="url" value={x.avatar_url} onChange={(e) => set({ avatar_url: e.target.value })} />
        </Field>
        <Field label={a.studios.description} wide>
          <textarea value={x.description} onChange={(e) => set({ description: e.target.value })} />
        </Field>
      </div>
      <div className={s.chips}>
        <Check label={a.studios.verified} checked={x.verified} onChange={(v) => set({ verified: v })} />
        {initial && <Check label={a.studios.archived} checked={x.archived} onChange={(v) => set({ archived: v })} />}
      </div>
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn" disabled={act.busy}>
          {initial ? a.common.save : a.common.create}
        </button>
      </div>
    </form>
  );
}
