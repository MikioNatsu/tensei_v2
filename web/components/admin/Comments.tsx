"use client";
import Link from "next/link";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { type AdminComment, type CommentReport, optNum, qs, useLoad, userName } from "@/lib/admin";
import { fmt } from "@/lib/i18n";
import { useDict } from "../providers";
import { Badge, Check, ErrorBox, Field, Loading, Modal, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

type Page = { items: AdminComment[]; next_before: number | null };

/** Moderation queue: reported comments first, or every comment with filters. */
export function CommentsAdmin() {
  const a = useAdminDict();
  const [filter, setFilter] = useState<"reported" | "all">("reported");
  const [deleted, setDeleted] = useState(false);
  const [userDraft, setUserDraft] = useState("");
  const [animeDraft, setAnimeDraft] = useState("");
  const [user, setUser] = useState<number | null>(null);
  const [anime, setAnime] = useState<number | null>(null);
  const [before, setBefore] = useState<number | null>(null);
  const list = useLoad<Page>(
    `/admin/comments${qs({ filter: filter === "all" ? "all" : null, deleted: deleted ? 1 : null, user, anime, before })}`,
  );
  const [reports, setReports] = useState<number | null>(null);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.comments}</h1>
      </div>
      <form
        className={s.toolbar}
        onSubmit={(e) => {
          e.preventDefault();
          setUser(optNum(userDraft));
          setAnime(optNum(animeDraft));
          setBefore(null);
        }}
      >
        <Field label={a.comments.where}>
          <select
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value as "reported" | "all");
              setBefore(null);
            }}
          >
            <option value="reported">{a.comments.reported}</option>
            <option value="all">{a.comments.all}</option>
          </select>
        </Field>
        <Field label={a.comments.userId}>
          <input type="number" min={1} value={userDraft} onChange={(e) => setUserDraft(e.target.value)} />
        </Field>
        <Field label={a.comments.animeId}>
          <input type="number" min={1} value={animeDraft} onChange={(e) => setAnimeDraft(e.target.value)} />
        </Field>
        <Check
          label={a.comments.showDeleted}
          checked={deleted}
          onChange={(v) => {
            setDeleted(v);
            setBefore(null);
          }}
        />
        <button type="submit" className="btn btn-quiet">
          {a.common.search}
        </button>
      </form>
      <ErrorBox error={list.error} onRetry={list.reload} />
      {!list.data && list.loading && <Loading />}
      {list.data && (
        <section className={`panel ${s.box}`}>
          {list.data.items.length === 0 ? (
            <p className={s.muted}>{filter === "reported" ? a.comments.queueEmpty : a.common.empty}</p>
          ) : (
            <div className={s.scroll}>
              <table className={s.table}>
                <thead>
                  <tr>
                    <th>{a.comments.body}</th>
                    <th>{a.comments.where}</th>
                    <th className={s.num}>{a.comments.reports}</th>
                    <th>{a.common.actions}</th>
                  </tr>
                </thead>
                <tbody>
                  {list.data.items.map((c) => (
                    <CommentRow key={c.id} c={c} onChanged={list.reload} onReports={() => setReports(c.id)} />
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className={s.row}>
            {before !== null && (
              <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setBefore(null)}>
                {a.common.prev}
              </button>
            )}
            {list.data.next_before !== null && (
              <button
                type="button"
                className={`btn btn-quiet ${s.small}`}
                onClick={() => setBefore(list.data?.next_before ?? null)}
              >
                {a.common.older}
              </button>
            )}
          </div>
        </section>
      )}
      {reports !== null && (
        <Modal title={fmt(a.comments.reportsTitle, { id: reports })} onClose={() => setReports(null)}>
          <Reports id={reports} />
        </Modal>
      )}
    </>
  );
}

function CommentRow({ c, onChanged, onReports }: { c: AdminComment; onChanged: () => void; onReports: () => void }) {
  const a = useAdminDict();
  const f = useFormat();
  const act = useAction();
  const run = async (action: "keep" | "delete" | "restore") => {
    if (await act.run(() => api(`/admin/comments/${c.id}/${action}`, { method: "POST" }))) onChanged();
  };
  return (
    <tr>
      <td style={{ maxWidth: "32rem", whiteSpace: "pre-wrap" }}>
        <div className={s.row}>
          <Link href={`/admin/users/${c.user_id}`}>{userName(c)}</Link>
          {c.banned_at && <Badge tone="sakura">{a.comments.banned}</Badge>}
          {c.spoiler && <Badge>{a.comments.spoiler}</Badge>}
          {c.hidden_at && <Badge tone="amber">{a.comments.hidden}</Badge>}
          {c.deleted_at && <Badge tone="sakura">{a.comments.deleted}</Badge>}
          {c.reviewed_at && <Badge tone="mint">{a.comments.reviewed}</Badge>}
        </div>
        {c.body}
        <div className={s.hint}>
          {f.dateTime(c.created_at)} · {a.comments.likes}: {f.n(c.likes)}
        </div>
        <ErrorBox error={act.error} />
      </td>
      <td>
        <Link href={`/anime/${c.anime_slug}/${c.episode_number}`} target="_blank">
          {c.anime_title}
        </Link>
        <div className={s.hint}>{fmt(a.comments.episode, { n: c.episode_number })}</div>
      </td>
      <td className={s.num}>
        {c.reports > 0 ? (
          <button
            type="button"
            className={`btn btn-quiet ${s.small}`}
            onClick={onReports}
            title={a.comments.showReports}
          >
            {f.n(c.reports)}
          </button>
        ) : (
          f.n(c.reports)
        )}
      </td>
      <td>
        <div className={s.row}>
          {c.deleted_at ? (
            <button
              type="button"
              className={`btn btn-quiet ${s.small}`}
              disabled={act.busy}
              onClick={() => run("restore")}
            >
              {a.comments.restore}
            </button>
          ) : (
            <>
              {(c.reports > 0 || c.hidden_at) && !c.reviewed_at && (
                <button
                  type="button"
                  className={`btn btn-quiet ${s.small}`}
                  disabled={act.busy}
                  onClick={() => run("keep")}
                >
                  {a.comments.keep}
                </button>
              )}
              <button
                type="button"
                className={`btn btn-quiet ${s.small}`}
                disabled={act.busy}
                onClick={() => run("delete")}
              >
                {a.comments.delete}
              </button>
            </>
          )}
        </div>
      </td>
    </tr>
  );
}

function Reports({ id }: { id: number }) {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const list = useLoad<{ items: CommentReport[] }>(`/admin/comments/${id}/reports`);
  if (list.error && !list.data) return <ErrorBox error={list.error} onRetry={list.reload} />;
  if (!list.data) return <Loading />;
  if (list.data.items.length === 0) return <p className={s.muted}>{a.common.empty}</p>;
  return (
    <table className={s.table}>
      <tbody>
        {list.data.items.map((r) => (
          <tr key={`${r.user_id}-${r.created_at}`}>
            <td>
              <Link href={`/admin/users/${r.user_id}`}>{userName(r)}</Link>
            </td>
            <td>{d.comments.reasons[r.reason] ?? r.reason}</td>
            <td>{f.dateTime(r.created_at)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
