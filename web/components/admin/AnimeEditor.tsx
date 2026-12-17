"use client";
import Link from "next/link";
import { useEffect, useState } from "react";
import { api, upload } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import {
  type AdminGenre,
  type AnimeDetail,
  type AnimeFull,
  can,
  type EpisodeRow,
  type Fandub,
  fromLocalInput,
  optNum,
  toLocalInput,
  useLoad,
} from "@/lib/admin";
import { fmt, title } from "@/lib/i18n";
import { useDict } from "../providers";
import { useSession } from "./Shell";
import { Badge, Check, ErrorBox, Field, Loading, Modal, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

const KINDS = ["tv", "movie", "ova", "ona", "special"];
const STATES = ["announced", "airing", "finished"];
const SEASONS = ["winter", "spring", "summer", "fall"];
const POLL_MS = 5000;

type AnimeDraft = {
  slug: string;
  title_uz: string;
  title_ru: string;
  title_original: string;
  synopsis_uz: string;
  synopsis_ru: string;
  poster_url: string;
  banner_url: string;
  kind: string;
  status: string;
  year: string;
  season: string;
  episodes_total: string;
  age_rating: string;
  score: string;
  access_tier: string;
  mal_id: string;
  anilist_id: string;
  genre_ids: number[];
};

function toDraft(x: AnimeFull | null, genres: number[]): AnimeDraft {
  const str = (v: number | null | undefined) => (v === null || v === undefined ? "" : String(v));
  return {
    slug: x?.slug ?? "",
    title_uz: x?.title_uz ?? "",
    title_ru: x?.title_ru ?? "",
    title_original: x?.title_original ?? "",
    synopsis_uz: x?.synopsis_uz ?? "",
    synopsis_ru: x?.synopsis_ru ?? "",
    poster_url: x?.poster_url ?? "",
    banner_url: x?.banner_url ?? "",
    kind: x?.kind ?? "tv",
    status: x?.status ?? "airing",
    year: str(x?.year),
    season: x?.season ?? "",
    episodes_total: str(x?.episodes_total),
    age_rating: x?.age_rating ?? "",
    score: str(x?.score),
    access_tier: x?.access_tier ?? "",
    mal_id: str(x?.mal_id),
    anilist_id: str(x?.anilist_id),
    genre_ids: genres,
  };
}

/** Creates (initial null) or edits an anime. */
export function AnimeForm({
  initial,
  onSaved,
}: {
  initial: AnimeDetail | null;
  onSaved: (saved: AnimeDetail) => void;
}) {
  const a = useAdminDict();
  const d = useDict();
  const genres = useLoad<{ items: AdminGenre[] }>("/admin/genres");
  const [f, setF] = useState<AnimeDraft>(() => toDraft(initial?.anime ?? null, initial?.genre_ids ?? []));
  const act = useAction();
  const set = (patch: Partial<AnimeDraft>) => setF((x) => ({ ...x, ...patch }));

  const save = async () => {
    const body = {
      ...f,
      year: optNum(f.year),
      season: f.season || null,
      episodes_total: optNum(f.episodes_total),
      score: optNum(f.score),
      mal_id: optNum(f.mal_id),
      anilist_id: optNum(f.anilist_id),
    };
    const out = await act.call(() =>
      api<AnimeDetail>(initial ? `/admin/anime/${initial.anime.id}` : "/admin/anime", {
        method: initial ? "PUT" : "POST",
        body,
      }),
    );
    if (out) onSaved(out);
  };

  const text = (key: keyof AnimeDraft, label: string, opts: { required?: boolean; type?: string } = {}) => (
    <Field label={label}>
      <input
        type={opts.type ?? "text"}
        required={opts.required}
        step={opts.type === "number" ? "any" : undefined}
        value={f[key] as string}
        onChange={(e) => set({ [key]: e.target.value } as Partial<AnimeDraft>)}
      />
    </Field>
  );

  return (
    <form
      className={s.form}
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <div className={s.grid2}>
        {text("slug", a.catalog.slug, { required: true })}
        {text("title_uz", a.catalog.titleUz, { required: true })}
        {text("title_ru", a.catalog.titleRu, { required: true })}
        {text("title_original", a.catalog.titleOriginal)}
        <Field label={a.catalog.kind}>
          <select value={f.kind} onChange={(e) => set({ kind: e.target.value })}>
            {KINDS.map((k) => (
              <option key={k} value={k}>
                {a.catalog.kinds[k]}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.catalog.status}>
          <select value={f.status} onChange={(e) => set({ status: e.target.value })}>
            {STATES.map((k) => (
              <option key={k} value={k}>
                {a.catalog.statuses[k]}
              </option>
            ))}
          </select>
        </Field>
        {text("year", a.catalog.year, { type: "number" })}
        <Field label={a.catalog.season}>
          <select value={f.season} onChange={(e) => set({ season: e.target.value })}>
            <option value="">{a.common.none}</option>
            {SEASONS.map((k) => (
              <option key={k} value={k}>
                {a.catalog.seasons[k]}
              </option>
            ))}
          </select>
        </Field>
        {text("episodes_total", a.catalog.episodesTotal, { type: "number" })}
        {text("age_rating", a.catalog.ageRating)}
        {text("score", a.catalog.score, { type: "number" })}
        <Field label={a.catalog.access}>
          <select value={f.access_tier} onChange={(e) => set({ access_tier: e.target.value })}>
            <option value="">{a.catalog.accessAll}</option>
            <option value="vip">{a.catalog.accessVip}</option>
          </select>
        </Field>
        {text("poster_url", a.catalog.poster, { type: "url" })}
        {text("banner_url", a.catalog.banner, { type: "url" })}
        {text("mal_id", a.catalog.malId, { type: "number" })}
        {text("anilist_id", a.catalog.anilistId, { type: "number" })}
        <Field label={a.catalog.synopsisUz} wide>
          <textarea value={f.synopsis_uz} onChange={(e) => set({ synopsis_uz: e.target.value })} />
        </Field>
        <Field label={a.catalog.synopsisRu} wide>
          <textarea value={f.synopsis_ru} onChange={(e) => set({ synopsis_ru: e.target.value })} />
        </Field>
      </div>
      <fieldset className={s.field}>
        <legend>{a.catalog.genres}</legend>
        <div className={s.chips}>
          {(genres.data?.items ?? []).map((g) => (
            <Check
              key={g.id}
              label={d.lang === "ru" ? g.name_ru : g.name_uz}
              checked={f.genre_ids.includes(g.id)}
              onChange={(on) =>
                set({ genre_ids: on ? [...f.genre_ids, g.id] : f.genre_ids.filter((id) => id !== g.id) })
              }
            />
          ))}
        </div>
      </fieldset>
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn" disabled={act.busy}>
          {initial ? a.common.save : a.common.create}
        </button>
        {act.done && <span className={s.ok}>{a.common.saved}</span>}
      </div>
    </form>
  );
}

export function AnimeEditor({ id }: { id: number }) {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const { role } = useSession();
  const detail = useLoad<AnimeDetail>(id ? `/admin/anime/${id}` : null);
  const fandubs = useLoad<{ items: Fandub[] }>("/admin/fandubs");
  const [episode, setEpisode] = useState<EpisodeRow | "new" | null>(null);
  const archive = useAction();
  const row = useAction();
  const [progress, setProgress] = useState<Record<number, number>>({});

  // While a video is queued or transcoding, ask again now and then.
  const busy = detail.data?.episodes.some((e) => e.media_state === "uploaded" || e.media_state === "processing");
  const { reload } = detail;
  useEffect(() => {
    if (!busy) return;
    const t = setInterval(reload, POLL_MS);
    return () => clearInterval(t);
  }, [busy, reload]);

  if (!id) return <p className={s.error}>{a.errors.not_found}</p>;
  if (detail.error && !detail.data) return <ErrorBox error={detail.error} onRetry={detail.reload} />;
  if (!detail.data) return <Loading />;

  const x = detail.data.anime;
  const episodes = [...detail.data.episodes].sort(
    (p, q) => p.number - q.number || (p.fandub_id ?? 0) - (q.fandub_id ?? 0),
  );
  const nextNumber = episodes.reduce((m, e) => Math.max(m, e.number), 0) + 1;

  const sendFile = async (e: EpisodeRow, file: File) => {
    setProgress((p) => ({ ...p, [e.id]: 0 }));
    await row.run(() =>
      upload(`/admin/episodes/${e.id}/source?name=${encodeURIComponent(file.name)}`, file, (p) =>
        setProgress((old) => ({ ...old, [e.id]: p })),
      ),
    );
    setProgress((p) => {
      const rest = { ...p };
      delete rest[e.id];
      return rest;
    });
    detail.reload();
  };

  return (
    <>
      <div className={s.head}>
        <div>
          <Link href="/admin/catalog" className={s.sub}>
            ← {a.catalog.back}
          </Link>
          <h1>{title(x, d.lang)}</h1>
          <span className={s.row}>
            <span className={s.mono}>/anime/{x.slug}</span>
            {x.access_tier === "vip" && <Badge tone="amber">VIP</Badge>}
            {x.archived_at && <Badge tone="sakura">{a.catalog.archived}</Badge>}
          </span>
        </div>
        {can.catalog(role) && (
          <button
            type="button"
            className="btn btn-quiet"
            disabled={archive.busy}
            title={a.catalog.archiveHint}
            onClick={async () => {
              if (await archive.run(() => api(`/admin/anime/${x.id}/archive`, { method: "POST" }))) detail.reload();
            }}
          >
            {x.archived_at ? a.catalog.unarchive : a.catalog.archive}
          </button>
        )}
      </div>
      <ErrorBox error={archive.error} />

      <section className={`panel ${s.box}`}>
        <div className={s.head}>
          <h2>{a.catalog.episodes}</h2>
          <button type="button" className="btn" onClick={() => setEpisode("new")}>
            {a.catalog.addEpisode}
          </button>
        </div>
        <ErrorBox error={row.error} />
        {episodes.length === 0 ? (
          <p className={s.muted}>{a.common.empty}</p>
        ) : (
          <div className={s.scroll}>
            <table className={s.table}>
              <thead>
                <tr>
                  <th className={s.num}>#</th>
                  <th>{a.catalog.fandub}</th>
                  <th>{a.catalog.epStatus}</th>
                  <th>{a.catalog.releasedAt}</th>
                  <th>{a.catalog.media}</th>
                  <th>{a.common.actions}</th>
                </tr>
              </thead>
              <tbody>
                {episodes.map((e) => (
                  <tr key={e.id}>
                    <td className={s.num}>
                      {e.number}
                      {e.title && <div className={s.muted}>{e.title}</div>}
                    </td>
                    <td>{e.fandub_name ?? a.catalog.noFandub}</td>
                    <td>
                      <Badge tone={e.status === "published" ? "mint" : undefined}>
                        {e.status === "published" ? a.catalog.publishedOne : a.catalog.draft}
                      </Badge>
                      {e.early_until && new Date(e.early_until) > new Date() && (
                        <div>
                          <Badge tone="amber">{fmt(a.catalog.earlyUntil, { t: f.dateTime(e.early_until) })}</Badge>
                        </div>
                      )}
                    </td>
                    <td>{f.dateTime(e.released_at)}</td>
                    <td>
                      <Badge
                        tone={
                          e.media_state === "ready"
                            ? "mint"
                            : e.media_state === "failed"
                              ? "sakura"
                              : e.media_state === "none"
                                ? undefined
                                : "cyan"
                        }
                      >
                        {a.catalog.mediaState[e.media_state] ?? e.media_state}
                      </Badge>
                      {e.media_error && <div className={s.pre}>{e.media_error}</div>}
                      {progress[e.id] !== undefined && (
                        <div>
                          <span className={s.hint}>
                            {fmt(a.catalog.uploading, { p: Math.round(progress[e.id] * 100) })}
                          </span>
                          <div className={s.progress}>
                            <span style={{ width: `${progress[e.id] * 100}%` }} />
                          </div>
                        </div>
                      )}
                    </td>
                    <td>
                      <div className={s.row}>
                        <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setEpisode(e)}>
                          {a.common.edit}
                        </button>
                        <label className={`btn btn-quiet ${s.small}`}>
                          {a.catalog.upload}
                          <input
                            type="file"
                            accept="video/*,.mkv"
                            className="sr-only"
                            disabled={progress[e.id] !== undefined || e.media_state === "processing"}
                            onChange={(ev) => {
                              const file = ev.target.files?.[0];
                              ev.target.value = "";
                              if (file) sendFile(e, file);
                            }}
                          />
                        </label>
                        {(e.media_state === "failed" || e.media_state === "ready") && (
                          <button
                            type="button"
                            className={`btn btn-quiet ${s.small}`}
                            disabled={row.busy}
                            onClick={async () => {
                              const ok = await row.run(() =>
                                api(`/admin/episodes/${e.id}/retranscode`, { method: "POST" }),
                              );
                              if (ok) detail.reload();
                            }}
                          >
                            {a.catalog.retranscode}
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {can.catalog(role) && (
        <section className={`panel ${s.box}`}>
          <h2>{a.catalog.nextTitle}</h2>
          <NextEpisodeForm key={`${x.id}-${x.next_episode_at ?? ""}`} anime={x} onSaved={detail.reload} />
        </section>
      )}

      <section className={`panel ${s.box}`}>
        <h2>{a.catalog.details}</h2>
        {can.catalog(role) ? (
          <AnimeForm key={x.id} initial={detail.data} onSaved={(saved) => detail.setData(saved)} />
        ) : (
          <p className={s.hint}>{a.catalog.readOnly}</p>
        )}
      </section>

      {episode && (
        <Modal
          title={episode === "new" ? a.catalog.addEpisode : `${a.fadmin.episode} ${episode.number}`}
          onClose={() => setEpisode(null)}
        >
          <EpisodeForm
            animeId={x.id}
            initial={episode === "new" ? null : episode}
            nextNumber={nextNumber}
            fandubs={(fandubs.data?.items ?? []).filter((fd) => !fd.archived_at)}
            onDone={() => {
              setEpisode(null);
              detail.reload();
            }}
          />
        </Modal>
      )}
    </>
  );
}

/** The next episode's number and time, shown on the schedule page. */
function NextEpisodeForm({ anime, onSaved }: { anime: AnimeFull; onSaved: () => void }) {
  const a = useAdminDict();
  const f = useFormat();
  const act = useAction();
  const [num, setNum] = useState(anime.next_episode_number ? String(anime.next_episode_number) : "");
  const [at, setAt] = useState(toLocalInput(anime.next_episode_at));
  const save = (body: { next_episode_number: number | null; next_episode_at: string | null }) =>
    act.run(() => api(`/admin/anime/${anime.id}/next-episode`, { method: "PUT", body })).then((ok) => ok && onSaved());

  return (
    <form
      className={s.form}
      onSubmit={(e) => {
        e.preventDefault();
        void save({ next_episode_number: num ? Number(num) : null, next_episode_at: fromLocalInput(at) });
      }}
    >
      <div className={s.toolbar}>
        <Field label={a.catalog.nextNumber}>
          <input type="number" min={1} max={5000} value={num} onChange={(e) => setNum(e.target.value)} />
        </Field>
        <Field label={a.catalog.nextAt}>
          <input type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} />
        </Field>
        <button type="submit" className="btn" disabled={act.busy}>
          {a.common.save}
        </button>
        <button
          type="button"
          className="btn btn-quiet"
          disabled={act.busy || (!anime.next_episode_number && !anime.next_episode_at)}
          onClick={() => void save({ next_episode_number: null, next_episode_at: null })}
        >
          {a.catalog.nextClear}
        </button>
      </div>
      <p className={s.hint}>
        {a.catalog.nextHint}
        {anime.airing_synced_at && <> {fmt(a.catalog.synced, { t: f.dateTime(anime.airing_synced_at) })}</>}
      </p>
      <ErrorBox error={act.error} />
    </form>
  );
}

type EpisodeDraft = {
  fandub_id: string;
  number: string;
  title: string;
  hls_url: string;
  duration_seconds: string;
  op_start: string;
  op_end: string;
  ed_start: string;
  status: string;
  released_at: string;
  early: boolean;
};

function EpisodeForm({
  animeId,
  initial,
  nextNumber,
  fandubs,
  onDone,
}: {
  animeId: number;
  initial: EpisodeRow | null;
  nextNumber: number;
  fandubs: Fandub[];
  onDone: () => void;
}) {
  const a = useAdminDict();
  const str = (v: number | null | undefined) => (v === null || v === undefined ? "" : String(v));
  const [f, setF] = useState<EpisodeDraft>(() => ({
    fandub_id: str(initial?.fandub_id),
    number: initial ? String(initial.number) : String(nextNumber),
    title: initial?.title ?? "",
    hls_url: initial?.hls_url ?? "",
    duration_seconds: str(initial?.duration_seconds ?? null),
    op_start: str(initial?.op_start),
    op_end: str(initial?.op_end),
    ed_start: str(initial?.ed_start),
    status: initial?.status === "published" ? "published" : "draft",
    released_at: toLocalInput(initial?.released_at ?? null),
    early: !!initial?.early_until,
  }));
  const act = useAction();
  const del = useAction();
  const set = (patch: Partial<EpisodeDraft>) => setF((x) => ({ ...x, ...patch }));

  const save = async () => {
    const body = {
      fandub_id: optNum(f.fandub_id),
      number: optNum(f.number) ?? 0,
      title: f.title,
      hls_url: f.hls_url,
      duration_seconds: optNum(f.duration_seconds) ?? 0,
      op_start: optNum(f.op_start),
      op_end: optNum(f.op_end),
      ed_start: optNum(f.ed_start),
      status: f.status,
      released_at: fromLocalInput(f.released_at),
      early: f.early,
    };
    const ok = await act.run(() =>
      api(initial ? `/admin/episodes/${initial.id}` : `/admin/anime/${animeId}/episodes`, {
        method: initial ? "PUT" : "POST",
        body,
      }),
    );
    if (ok) onDone();
  };

  const num = (key: keyof EpisodeDraft, label: string) => (
    <Field label={label}>
      <input
        type="number"
        min={0}
        value={f[key] as string}
        onChange={(e) => set({ [key]: e.target.value } as Partial<EpisodeDraft>)}
      />
    </Field>
  );

  return (
    <form
      className={s.form}
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <div className={s.grid2}>
        <Field label={a.catalog.number}>
          <input type="number" min={0} required value={f.number} onChange={(e) => set({ number: e.target.value })} />
        </Field>
        <Field label={a.catalog.fandub}>
          <select value={f.fandub_id} onChange={(e) => set({ fandub_id: e.target.value })}>
            <option value="">{a.catalog.noFandub}</option>
            {fandubs.map((fd) => (
              <option key={fd.id} value={fd.id}>
                {fd.name}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.catalog.epTitle}>
          <input value={f.title} onChange={(e) => set({ title: e.target.value })} />
        </Field>
        <Field label={a.catalog.epStatus}>
          <select value={f.status} onChange={(e) => set({ status: e.target.value })}>
            <option value="draft">{a.catalog.draft}</option>
            <option value="published">{a.catalog.publishedOne}</option>
          </select>
        </Field>
        <Field label={a.catalog.hls} wide>
          <input type="url" value={f.hls_url} onChange={(e) => set({ hls_url: e.target.value })} />
        </Field>
        {num("duration_seconds", a.catalog.duration)}
        {num("op_start", a.catalog.opStart)}
        {num("op_end", a.catalog.opEnd)}
        {num("ed_start", a.catalog.edStart)}
        <Field label={a.catalog.releasedAt}>
          <input type="datetime-local" value={f.released_at} onChange={(e) => set({ released_at: e.target.value })} />
        </Field>
      </div>
      <Check label={a.catalog.early} checked={f.early} onChange={(v) => set({ early: v })} />
      <p className={s.hint}>{a.catalog.earlyHint}</p>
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
              if (!window.confirm(fmt(a.catalog.deleteConfirm, { n: initial.number }))) return;
              if (await del.run(() => api(`/admin/episodes/${initial.id}`, { method: "DELETE" }))) onDone();
            }}
          >
            {a.catalog.deleteEpisode}
          </button>
        )}
      </div>
    </form>
  );
}
