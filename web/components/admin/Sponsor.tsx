"use client";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { fromLocalInput, type Sponsor, toLocalInput, useLoad } from "@/lib/admin";
import { Badge, Check, ErrorBox, Field, Loading, Modal, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

export function SponsorClips() {
  const a = useAdminDict();
  const f = useFormat();
  const list = useLoad<{ items: Sponsor[] }>("/admin/sponsor");
  const [edit, setEdit] = useState<Sponsor | "new" | null>(null);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.sponsor}</h1>
        <button type="button" className="btn" onClick={() => setEdit("new")}>
          {a.sponsor.newClip}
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
                    <th>{a.sponsor.title}</th>
                    <th>{a.common.from}</th>
                    <th className={s.num}>{a.sponsor.today}</th>
                    <th className={s.num}>{a.sponsor.views}</th>
                    <th className={s.num}>{a.sponsor.credited}</th>
                    <th className={s.num}>{a.sponsor.clicks}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {list.data.items.map((c) => (
                    <tr key={c.id}>
                      <td>
                        {c.title} {!c.active && <Badge tone="sakura">{a.common.inactive}</Badge>}
                        <div className={s.hint}>
                          {c.duration_seconds} s{c.daily_cap > 0 && ` · ${a.sponsor.cap}: ${c.daily_cap}`}
                        </div>
                      </td>
                      <td>
                        {f.date(c.starts_at)} → {f.date(c.ends_at)}
                      </td>
                      <td className={s.num}>{f.n(c.views_today)}</td>
                      <td className={s.num}>
                        {f.n(c.views)}
                        {c.impressions_target > 0 && <span className={s.muted}> / {f.n(c.impressions_target)}</span>}
                      </td>
                      <td className={s.num}>{f.n(c.credited)}</td>
                      <td className={s.num}>
                        {f.n(c.clicks)} <span className={s.muted}>({f.pct(c.clicks, c.views)})</span>
                      </td>
                      <td>
                        <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setEdit(c)}>
                          {a.common.edit}
                        </button>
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
        <Modal title={edit === "new" ? a.sponsor.newClip : edit.title} onClose={() => setEdit(null)}>
          <ClipForm
            initial={edit === "new" ? null : edit}
            onDone={() => {
              setEdit(null);
              list.reload();
            }}
          />
        </Modal>
      )}
    </>
  );
}

function ClipForm({ initial, onDone }: { initial: Sponsor | null; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [c, setC] = useState(() => ({
    title: initial?.title ?? "",
    video_url: initial?.video_url ?? "",
    link_url: initial?.link_url ?? "",
    duration_seconds: String(initial?.duration_seconds ?? 20),
    daily_cap: String(initial?.daily_cap ?? 0),
    impressions_target: String(initial?.impressions_target ?? 0),
    starts_at: toLocalInput(initial?.starts_at ?? null),
    ends_at: toLocalInput(initial?.ends_at ?? null),
    active: initial?.active ?? true,
  }));
  const set = (patch: Partial<typeof c>) => setC((v) => ({ ...v, ...patch }));

  return (
    <form
      className={s.form}
      onSubmit={async (e) => {
        e.preventDefault();
        const body = {
          ...c,
          duration_seconds: Number(c.duration_seconds),
          daily_cap: Number(c.daily_cap),
          impressions_target: Number(c.impressions_target),
          starts_at: fromLocalInput(c.starts_at),
          ends_at: fromLocalInput(c.ends_at),
        };
        const ok = await act.run(() =>
          api(initial ? `/admin/sponsor/${initial.id}` : "/admin/sponsor", { method: initial ? "PUT" : "POST", body }),
        );
        if (ok) onDone();
      }}
    >
      <div className={s.grid2}>
        <Field label={a.sponsor.title} wide>
          <input required value={c.title} onChange={(e) => set({ title: e.target.value })} />
        </Field>
        <Field label={a.sponsor.video} wide>
          <input type="url" required value={c.video_url} onChange={(e) => set({ video_url: e.target.value })} />
        </Field>
        <Field label={a.sponsor.link} wide>
          <input type="url" value={c.link_url} onChange={(e) => set({ link_url: e.target.value })} />
        </Field>
        <Field label={a.sponsor.duration}>
          <input
            type="number"
            min={1}
            required
            value={c.duration_seconds}
            onChange={(e) => set({ duration_seconds: e.target.value })}
          />
        </Field>
        <Field label={a.sponsor.dailyCap}>
          <input type="number" min={0} value={c.daily_cap} onChange={(e) => set({ daily_cap: e.target.value })} />
        </Field>
        <Field label={a.sponsor.target}>
          <input
            type="number"
            min={0}
            value={c.impressions_target}
            onChange={(e) => set({ impressions_target: e.target.value })}
          />
        </Field>
        <Field label={a.common.from}>
          <input type="datetime-local" value={c.starts_at} onChange={(e) => set({ starts_at: e.target.value })} />
        </Field>
        <Field label={a.common.to}>
          <input type="datetime-local" value={c.ends_at} onChange={(e) => set({ ends_at: e.target.value })} />
        </Field>
      </div>
      <Check label={a.common.active} checked={c.active} onChange={(v) => set({ active: v })} />
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn" disabled={act.busy}>
          {initial ? a.common.save : a.common.create}
        </button>
      </div>
    </form>
  );
}
