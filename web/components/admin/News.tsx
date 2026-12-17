"use client";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { fromLocalInput, type NewsFull, type NewsRow, type Paged, qs, toLocalInput, useLoad } from "@/lib/admin";
import { useDict } from "../providers";
import { Badge, Check, ErrorBox, Field, Loading, Modal, Pager, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

const KINDS = ["news", "announcement", "release", "review", "guide", "industry"];
const LIMIT = 30;

/** Staff list of news posts: drafts, scheduled and live ones. */
export function NewsAdmin() {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const [draft, setDraft] = useState("");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const list = useLoad<Paged<NewsRow>>(`/admin/news${qs({ q, page, limit: LIMIT })}`);
  const [edit, setEdit] = useState<number | "new" | null>(null);
  const [now] = useState(() => Date.now());

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.news}</h1>
        <button type="button" className="btn" onClick={() => setEdit("new")}>
          {a.news.newPost}
        </button>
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
          <input value={draft} onChange={(e) => setDraft(e.target.value)} placeholder={a.news.searchPh} />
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
                    <th>{d.lang === "ru" ? a.news.titleRu : a.news.titleUz}</th>
                    <th>{a.news.kind}</th>
                    <th>{a.news.publishedAt}</th>
                    <th>{a.news.author}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {list.data.items.map((n) => {
                    const at = n.published_at ? new Date(n.published_at).getTime() : null;
                    return (
                      <tr key={n.id}>
                        <td>
                          {d.lang === "ru" ? n.title_ru : n.title_uz}{" "}
                          {n.pinned && <Badge tone="amber">{a.news.pinned}</Badge>}
                          <div className={s.hint}>{n.slug}</div>
                        </td>
                        <td>{a.news.kinds[n.kind] ?? n.kind}</td>
                        <td>
                          {at === null ? (
                            <Badge tone="sakura">{a.news.draft}</Badge>
                          ) : at > now ? (
                            <Badge>{a.news.scheduled}</Badge>
                          ) : (
                            <Badge tone="mint">{a.news.live}</Badge>
                          )}
                          {n.published_at && <div className={s.hint}>{f.dateTime(n.published_at)}</div>}
                        </td>
                        <td>{n.author_name || a.common.none}</td>
                        <td>
                          <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setEdit(n.id)}>
                            {a.common.edit}
                          </button>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
          <Pager page={page} total={list.data.total} limit={LIMIT} onPage={setPage} />
        </section>
      )}
      {edit !== null && (
        <Modal title={edit === "new" ? a.news.newPost : a.common.edit} onClose={() => setEdit(null)}>
          <NewsLoader
            id={edit === "new" ? null : edit}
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

function NewsLoader({ id, onDone }: { id: number | null; onDone: () => void }) {
  const full = useLoad<NewsFull>(id === null ? null : `/admin/news/${id}`);
  if (id === null) return <NewsForm initial={null} onDone={onDone} />;
  if (full.error && !full.data) return <ErrorBox error={full.error} onRetry={full.reload} />;
  if (!full.data) return <Loading />;
  return <NewsForm initial={full.data} onDone={onDone} />;
}

function NewsForm({ initial, onDone }: { initial: NewsFull | null; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const del = useAction();
  const [n, setN] = useState(() => ({
    slug: initial?.slug ?? "",
    kind: initial?.kind ?? "news",
    title_uz: initial?.title_uz ?? "",
    title_ru: initial?.title_ru ?? "",
    summary_uz: initial?.summary_uz ?? "",
    summary_ru: initial?.summary_ru ?? "",
    body_uz: initial?.body_uz ?? "",
    body_ru: initial?.body_ru ?? "",
    cover_url: initial?.cover_url ?? "",
    anime_id: initial?.anime_id ? String(initial.anime_id) : "",
    tags: (initial?.tags ?? []).join(", "),
    source_name: initial?.source_name ?? "",
    source_url: initial?.source_url ?? "",
    pinned: initial?.pinned ?? false,
    published_at: toLocalInput(initial?.published_at ?? null),
  }));
  const set = (patch: Partial<typeof n>) => setN((v) => ({ ...v, ...patch }));

  return (
    <form
      className={s.form}
      onSubmit={async (e) => {
        e.preventDefault();
        const body = {
          ...n,
          anime_id: n.anime_id.trim() ? Number(n.anime_id) : null,
          tags: n.tags
            .split(",")
            .map((t) => t.trim())
            .filter(Boolean),
          published_at: fromLocalInput(n.published_at),
        };
        const ok = await act.run(() =>
          api(initial ? `/admin/news/${initial.id}` : "/admin/news", { method: initial ? "PUT" : "POST", body }),
        );
        if (ok) onDone();
      }}
    >
      <div className={s.grid2}>
        <Field label={a.news.slug}>
          <input
            required
            pattern="[a-z0-9]+(-[a-z0-9]+)*"
            value={n.slug}
            onChange={(e) => set({ slug: e.target.value })}
          />
        </Field>
        <Field label={a.news.kind}>
          <select value={n.kind} onChange={(e) => set({ kind: e.target.value })}>
            {KINDS.map((k) => (
              <option key={k} value={k}>
                {a.news.kinds[k]}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.news.titleUz}>
          <input required maxLength={200} value={n.title_uz} onChange={(e) => set({ title_uz: e.target.value })} />
        </Field>
        <Field label={a.news.titleRu}>
          <input required maxLength={200} value={n.title_ru} onChange={(e) => set({ title_ru: e.target.value })} />
        </Field>
        <Field label={a.news.summaryUz}>
          <textarea
            rows={2}
            maxLength={500}
            value={n.summary_uz}
            onChange={(e) => set({ summary_uz: e.target.value })}
          />
        </Field>
        <Field label={a.news.summaryRu}>
          <textarea
            rows={2}
            maxLength={500}
            value={n.summary_ru}
            onChange={(e) => set({ summary_ru: e.target.value })}
          />
        </Field>
        <Field label={a.news.bodyUz} wide>
          <textarea required rows={10} value={n.body_uz} onChange={(e) => set({ body_uz: e.target.value })} />
        </Field>
        <Field label={a.news.bodyRu} wide>
          <textarea rows={10} value={n.body_ru} onChange={(e) => set({ body_ru: e.target.value })} />
        </Field>
        <Field label={a.news.cover} wide>
          <input value={n.cover_url} onChange={(e) => set({ cover_url: e.target.value })} />
        </Field>
        <Field label={a.news.animeId}>
          <input type="number" min={1} value={n.anime_id} onChange={(e) => set({ anime_id: e.target.value })} />
        </Field>
        <Field label={a.news.tags}>
          <input value={n.tags} onChange={(e) => set({ tags: e.target.value })} />
        </Field>
        <Field label={a.news.sourceName}>
          <input maxLength={120} value={n.source_name} onChange={(e) => set({ source_name: e.target.value })} />
        </Field>
        <Field label={a.news.sourceUrl}>
          <input type="url" value={n.source_url} onChange={(e) => set({ source_url: e.target.value })} />
        </Field>
        <Field label={a.news.publishedAt}>
          <input type="datetime-local" value={n.published_at} onChange={(e) => set({ published_at: e.target.value })} />
        </Field>
        <Check label={a.news.pinned} checked={n.pinned} onChange={(v) => set({ pinned: v })} />
      </div>
      <p className={s.hint}>{a.news.publishedHint}</p>
      <ErrorBox error={act.error ?? del.error} />
      <div className={s.row}>
        <button type="submit" className="btn" disabled={act.busy}>
          {initial ? a.common.save : a.common.create}
        </button>
        {initial && (
          <button
            type="button"
            className="btn btn-quiet"
            disabled={del.busy}
            onClick={async () => {
              if (!window.confirm(a.news.deleteConfirm)) return;
              if (await del.run(() => api(`/admin/news/${initial.id}`, { method: "DELETE" }))) onDone();
            }}
          >
            {a.news.delete}
          </button>
        )}
      </div>
    </form>
  );
}
