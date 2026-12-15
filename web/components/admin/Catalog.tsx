"use client";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { type AdminGenre, type AnimeDetail, type AnimeRow, can, type Paged, qs, useLoad } from "@/lib/admin";
import { title } from "@/lib/i18n";
import { useDict } from "../providers";
import { AnimeForm } from "./AnimeEditor";
import { useSession } from "./Shell";
import { Badge, Check, ErrorBox, Field, Loading, Modal, Pager, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

export function CatalogList() {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const router = useRouter();
  const { role } = useSession();
  const [draft, setDraft] = useState("");
  const [q, setQ] = useState("");
  const [archived, setArchived] = useState(false);
  const [page, setPage] = useState(1);
  const [dialog, setDialog] = useState<"anime" | "genres" | null>(null);
  const list = useLoad<Paged<AnimeRow>>(`/admin/anime${qs({ q, archived, page })}`);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.catalog}</h1>
        {can.catalog(role) && (
          <div className={s.row}>
            <button type="button" className="btn btn-quiet" onClick={() => setDialog("genres")}>
              {a.catalog.genresTitle}
            </button>
            <button type="button" className="btn" onClick={() => setDialog("anime")}>
              {a.catalog.newAnime}
            </button>
          </div>
        )}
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
          <input value={draft} onChange={(e) => setDraft(e.target.value)} placeholder={a.catalog.searchPh} />
        </label>
        <button type="submit" className="btn btn-quiet">
          {a.common.search}
        </button>
        <Check
          label={a.catalog.showArchived}
          checked={archived}
          onChange={(v) => {
            setArchived(v);
            setPage(1);
          }}
        />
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
                    <th>{a.fadmin.anime}</th>
                    <th>{a.catalog.kind}</th>
                    <th>{a.catalog.status}</th>
                    <th className={s.num}>{a.catalog.year}</th>
                    <th className={s.num}>{a.catalog.episodes}</th>
                    <th>{a.common.updated}</th>
                  </tr>
                </thead>
                <tbody>
                  {list.data.items.map((r) => (
                    <tr key={r.id}>
                      <td className={s.muted}>{r.id}</td>
                      <td>
                        <Link href={`/admin/catalog/${r.id}`}>{title(r, d.lang)}</Link>{" "}
                        <span className={s.row}>
                          <span className={s.mono}>{r.slug}</span>
                          {r.access_tier === "vip" && <Badge tone="amber">VIP</Badge>}
                          {r.archived_at && <Badge tone="sakura">{a.catalog.archived}</Badge>}
                        </span>
                      </td>
                      <td>{a.catalog.kinds[r.kind] ?? r.kind}</td>
                      <td>{a.catalog.statuses[r.status] ?? r.status}</td>
                      <td className={s.num}>{r.year ?? "—"}</td>
                      <td className={s.num}>
                        {f.n(r.published)} / {f.n(r.episodes)}
                      </td>
                      <td>{f.date(r.updated_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <Pager page={list.data.page} total={list.data.total} limit={list.data.limit} onPage={setPage} />
        </section>
      )}
      {dialog === "anime" && (
        <Modal title={a.catalog.newAnime} onClose={() => setDialog(null)}>
          <AnimeForm
            initial={null}
            onSaved={(saved: AnimeDetail) => {
              setDialog(null);
              router.push(`/admin/catalog/${saved.anime.id}`);
            }}
          />
        </Modal>
      )}
      {dialog === "genres" && (
        <Modal title={a.catalog.genresTitle} onClose={() => setDialog(null)}>
          <Genres />
        </Modal>
      )}
    </>
  );
}

type GenreDraft = { slug: string; name_uz: string; name_ru: string };

function Genres() {
  const a = useAdminDict();
  const list = useLoad<{ items: AdminGenre[] }>("/admin/genres");
  const act = useAction();
  const [edit, setEdit] = useState<number | null>(null);
  const [form, setForm] = useState<GenreDraft>({ slug: "", name_uz: "", name_ru: "" });

  const save = async () => {
    const ok = await act.run(() =>
      api(edit ? `/admin/genres/${edit}` : "/admin/genres", { method: edit ? "PUT" : "POST", body: form }),
    );
    if (ok) {
      setEdit(null);
      setForm({ slug: "", name_uz: "", name_ru: "" });
      list.reload();
    }
  };

  return (
    <>
      <ErrorBox error={list.error} onRetry={list.reload} />
      {list.data && (
        <div className={s.scroll}>
          <table className={s.table}>
            <thead>
              <tr>
                <th>{a.studios.slug}</th>
                <th>{a.catalog.nameUz}</th>
                <th>{a.catalog.nameRu}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.data.items.map((g) => (
                <tr key={g.id}>
                  <td className={s.mono}>{g.slug}</td>
                  <td>{g.name_uz}</td>
                  <td>{g.name_ru}</td>
                  <td>
                    <button
                      type="button"
                      className={`btn btn-quiet ${s.small}`}
                      onClick={() => {
                        setEdit(g.id);
                        setForm({ slug: g.slug, name_uz: g.name_uz, name_ru: g.name_ru });
                      }}
                    >
                      {a.common.edit}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <form
        className={s.form}
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        <h3>{edit ? a.common.edit : a.catalog.newGenre}</h3>
        <div className={s.grid2}>
          <Field label={a.studios.slug}>
            <input required value={form.slug} onChange={(e) => setForm({ ...form, slug: e.target.value })} />
          </Field>
          <Field label={a.catalog.nameUz}>
            <input required value={form.name_uz} onChange={(e) => setForm({ ...form, name_uz: e.target.value })} />
          </Field>
          <Field label={a.catalog.nameRu}>
            <input required value={form.name_ru} onChange={(e) => setForm({ ...form, name_ru: e.target.value })} />
          </Field>
        </div>
        <ErrorBox error={act.error} />
        <div className={s.row}>
          <button type="submit" className="btn" disabled={act.busy}>
            {edit ? a.common.save : a.common.create}
          </button>
          {edit && (
            <button
              type="button"
              className="btn btn-quiet"
              onClick={() => {
                setEdit(null);
                setForm({ slug: "", name_uz: "", name_ru: "" });
              }}
            >
              {a.common.cancel}
            </button>
          )}
        </div>
      </form>
    </>
  );
}
