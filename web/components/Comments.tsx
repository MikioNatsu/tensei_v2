"use client";
// Episode comments: one thread for every dub of an episode. Timestamps seek
// the player; spoilers stay blurred until tapped.
import { useCallback, useEffect, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { fmt, num } from "@/lib/i18n";
import { playerTime, seekPlayer } from "@/lib/player-events";
import { clock, dateTime } from "@/lib/time";
import type { Comment, CommentPage, Rewards } from "@/lib/types";
import type { Dict } from "@/lib/i18n";
import { Avatar } from "./Avatar";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import styles from "./Comments.module.css";

const MAX_LENGTH = 1000;
const REASONS = ["spoiler", "spam", "abuse", "other"] as const;

function errorText(e: unknown, d: Dict): string {
  if (e instanceof ApiFailure) {
    const details = (e.error.details ?? {}) as Record<string, number>;
    const n = details.max_length ?? details.min_level ?? details.per_hour ?? "";
    const msg = (d.comments.errors as Record<string, string>)[e.error.code];
    if (msg) return fmt(msg, { n });
  }
  return d.comments.errors.generic;
}

function ago(iso: string, d: Dict, now: number): string {
  const s = Math.max(0, (now - new Date(iso).getTime()) / 1000);
  if (s < 60) return d.comments.justNow;
  if (s < 3600) return fmt(d.comments.minutesAgo, { n: Math.floor(s / 60) });
  if (s < 86400) return fmt(d.comments.hoursAgo, { n: Math.floor(s / 3600) });
  return dateTime(iso, d.locale);
}

export function Comments({ slug, number }: { slug: string; number: number }) {
  const d = useDict();
  const { me, celebrate } = useViewer();
  const base = `/anime/${encodeURIComponent(slug)}/episodes/${number}/comments`;
  const [sort, setSort] = useState<"new" | "top">("new");
  const [page, setPage] = useState<CommentPage | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [failed, setFailed] = useState(false);

  const load = useCallback(
    async (before?: number) => {
      const qs = new URLSearchParams({ sort, limit: "20" });
      if (before) qs.set("before", String(before));
      const p = await api<CommentPage>(`${base}?${qs}`);
      setPage((cur) => (before && cur ? { ...p, items: [...cur.items, ...p.items] } : p));
    },
    [base, sort],
  );

  useEffect(() => {
    let live = true;
    api<CommentPage>(`${base}?sort=${sort}&limit=20`)
      .then((p) => live && (setPage(p), setFailed(false)))
      .catch(() => live && setFailed(true));
    return () => {
      live = false;
    };
  }, [base, sort, me?.user?.id]);

  const more = async () => {
    if (!page?.next_before) return;
    setLoadingMore(true);
    await load(page.next_before).catch(() => undefined);
    setLoadingMore(false);
  };

  const update = (id: number, patch: Partial<Comment> | null) =>
    setPage((p) =>
      p && {
        ...p,
        total: patch === null ? Math.max(0, p.total - 1) : p.total,
        items: patch === null ? p.items.filter((c) => c.id !== id) : p.items.map((c) => (c.id === id ? { ...c, ...patch } : c)),
      },
    );

  return (
    <section aria-labelledby="comments" className={styles.wrap}>
      <header className={styles.head}>
        <h2 id="comments">
          {d.comments.title}
          {page && page.total > 0 && <span className={styles.count}>{num(page.total)}</span>}
        </h2>
        <div className={styles.sort} role="group" aria-label={d.comments.title}>
          {(["new", "top"] as const).map((s) => (
            <button key={s} type="button" aria-pressed={sort === s} onClick={() => setSort(s)}>
              {s === "new" ? d.comments.sortNew : d.comments.sortTop}
            </button>
          ))}
        </div>
      </header>

      {me?.user ? (
        <Composer
          base={base}
          onPosted={(r) => {
            celebrate(r);
            if (sort === "new") void load().catch(() => undefined);
            else setSort("new");
          }}
        />
      ) : me ? (
        <div className={`panel ${styles.gate}`}>
          <p>{d.comments.login}</p>
          <LoginButton />
        </div>
      ) : null}

      {failed && <p className={styles.note}>{d.comments.errors.generic}</p>}
      {page && page.items.length === 0 && <p className={styles.note}>{d.comments.empty}</p>}
      {page && page.items.length > 0 && (
        <ol className={styles.list}>
          {page.items.map((c) => (
            <CommentRow key={c.id} c={c} signedIn={!!me?.user} onChange={(patch) => update(c.id, patch)} />
          ))}
        </ol>
      )}
      {!page && !failed && <div className={styles.skeleton} aria-hidden />}
      {page?.next_before && (
        <button type="button" className="btn btn-quiet" disabled={loadingMore} onClick={more}>
          {d.comments.more}
        </button>
      )}
    </section>
  );
}

function Composer({ base, onPosted }: { base: string; onPosted: (r: Rewards) => void }) {
  const d = useDict();
  const [body, setBody] = useState("");
  const [spoiler, setSpoiler] = useState(false);
  const [ts, setTs] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!body.trim() || busy) return;
    setBusy(true);
    setError("");
    try {
      const res = await api<{ rewards: Rewards }>(base, { method: "POST", body: { body, spoiler, ts_seconds: ts } });
      setBody("");
      setSpoiler(false);
      setTs(null);
      onPosted(res.rewards);
    } catch (err) {
      setError(errorText(err, d));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className={`panel ${styles.composer}`} onSubmit={submit}>
      <textarea
        value={body}
        maxLength={MAX_LENGTH}
        rows={3}
        placeholder={d.comments.placeholder}
        aria-label={d.comments.placeholder}
        onChange={(e) => setBody(e.target.value)}
      />
      <div className={styles.composerRow}>
        <label className={styles.check}>
          <input type="checkbox" checked={spoiler} onChange={(e) => setSpoiler(e.target.checked)} />
          {d.comments.spoiler}
        </label>
        <label className={styles.check}>
          <input
            type="checkbox"
            checked={ts !== null}
            onChange={(e) => setTs(e.target.checked ? (playerTime() ?? 0) : null)}
          />
          {fmt(d.comments.addTime, { t: clock(ts ?? 0) })}
        </label>
        <span className={styles.chars}>
          {body.length}/{MAX_LENGTH}
        </span>
        <button type="submit" className="btn" disabled={busy || !body.trim()}>
          {busy ? d.comments.sending : d.comments.send}
        </button>
      </div>
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
    </form>
  );
}

function CommentRow({
  c,
  signedIn,
  onChange,
}: {
  c: Comment;
  signedIn: boolean;
  onChange: (patch: Partial<Comment> | null) => void;
}) {
  const d = useDict();
  const { toast } = useViewer();
  const [shown, setShown] = useState(!c.spoiler);
  const [reporting, setReporting] = useState(false);
  const [now] = useState(() => Date.now());

  const like = async () => {
    const liked = !c.liked;
    onChange({ liked, likes: c.likes + (liked ? 1 : -1) });
    try {
      const r = await api<{ likes: number; liked: boolean }>(`/comments/${c.id}/like`, { method: "POST", body: { liked } });
      onChange(r);
    } catch (e) {
      onChange({ liked: c.liked, likes: c.likes });
      toast(errorText(e, d));
    }
  };

  const remove = async () => {
    if (!window.confirm(d.comments.deleteConfirm)) return;
    try {
      await api(`/comments/${c.id}`, { method: "DELETE" });
      onChange(null);
    } catch (e) {
      toast(errorText(e, d));
    }
  };

  const report = async (reason: string) => {
    setReporting(false);
    try {
      await api(`/comments/${c.id}/report`, { method: "POST", body: { reason } });
      toast(d.comments.reported);
    } catch (e) {
      toast(errorText(e, d));
    }
  };

  const a = c.author;
  return (
    <li className={`${styles.item} ${c.hidden ? styles.hiddenItem : ""}`}>
      <div className={styles.avatar} aria-hidden>
        <Avatar look={a.look} crop="bust" />
      </div>
      <div className={styles.main}>
        <div className={styles.meta}>
          <span className={styles.name}>{a.name}</span>
          <span className={styles.rank} data-rank={a.rank} title={fmt(d.auth.level, { n: a.level })}>
            {a.rank} · {a.level}
          </span>
          {a.role && <span className={styles.staff}>{d.comments.staff[a.role] ?? a.role}</span>}
          {a.vip && <span className={styles.vip}>VIP</span>}
          <time className={styles.time} dateTime={c.created_at}>
            {ago(c.created_at, d, now)}
          </time>
        </div>
        {c.hidden && <p className={styles.hiddenNote}>{d.comments.hidden}</p>}
        <div className={styles.body}>
          {c.ts_seconds !== null && (
            <button type="button" className={styles.ts} onClick={() => seekPlayer(c.ts_seconds!)}>
              {clock(c.ts_seconds)}
            </button>
          )}
          {shown ? (
            <p className={styles.text}>{c.body}</p>
          ) : (
            <button type="button" className={styles.spoiler} onClick={() => setShown(true)}>
              <span className={styles.blur} aria-hidden>
                {c.body}
              </span>
              <span className={styles.reveal}>{d.comments.showSpoiler}</span>
            </button>
          )}
        </div>
        <div className={styles.actions}>
          <button
            type="button"
            className={styles.like}
            aria-pressed={c.liked}
            disabled={!signedIn || c.mine}
            onClick={like}
            aria-label={d.comments.like}
          >
            ♥ {c.likes > 0 ? num(c.likes) : ""}
          </button>
          {c.mine ? (
            <button type="button" className={styles.action} onClick={remove}>
              {d.comments.delete}
            </button>
          ) : (
            signedIn && (
              <span className={styles.reportWrap}>
                <button
                  type="button"
                  className={styles.action}
                  aria-expanded={reporting}
                  onClick={() => setReporting((r) => !r)}
                >
                  {d.comments.report}
                </button>
                {reporting && (
                  <span className={styles.reasons}>
                    {REASONS.map((r) => (
                      <button key={r} type="button" onClick={() => report(r)}>
                        {d.comments.reasons[r]}
                      </button>
                    ))}
                  </span>
                )}
              </span>
            )
          )}
        </div>
      </div>
    </li>
  );
}
