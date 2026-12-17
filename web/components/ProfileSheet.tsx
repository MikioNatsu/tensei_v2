"use client";

import Link from "next/link";
import { useEffect, useState, useSyncExternalStore } from "react";
import { api } from "@/lib/client";
import { fmt, num, title } from "@/lib/i18n";
import type { MyFollows, Profile, ReferralInfo } from "@/lib/types";
import { Avatar } from "./Avatar";
import { LoginButton } from "./Hud";
import { RewardChips } from "./RewardChips";
import { useDict, useViewer } from "./providers";
import styles from "./ProfileSheet.module.css";

/** GET /me/profile as a character sheet. */
export function ProfileSheet() {
  const d = useDict();
  const { me, logout } = useViewer();
  const signedIn = !!me?.user;
  const [p, setP] = useState<Profile | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (!signedIn) return;
    api<Profile>("/me/profile")
      .then(setP)
      .catch(() => setFailed(true));
  }, [signedIn]);

  if (!me) return <div className={styles.skeleton} aria-hidden />;
  if (!me.user) {
    return (
      <section className={`panel ${styles.gate}`}>
        <p>{d.profile.login}</p>
        <LoginButton />
      </section>
    );
  }
  if (!p) return failed ? <p role="alert">{d.common.error}</p> : <div className={styles.skeleton} aria-hidden />;

  const u = me.user;
  const pct = Math.round((p.xp_into / p.xp_next) * 100);
  // Month names come from the dictionary: browsers lack Uzbek month names.
  const joined = new Date(new Date(p.since).getTime() + 5 * 3600_000); // Tashkent
  const since = `${d.profile.months[joined.getUTCMonth()]} ${joined.getUTCFullYear()}`;
  return (
    <div className={styles.sheet}>
      <section className={`panel ${styles.card}`} data-rank={p.rank} aria-labelledby="profile-name">
        <div className={`${styles.emblem} ${me.avatar?.body ? styles.withFigure : ""}`}>
          {me.avatar?.body && <Avatar look={me.avatar} className={styles.figure} label={d.avatar.you} />}
          <span aria-label={fmt(d.game.rank, { r: p.rank })}>{p.rank}</span>
        </div>
        <div className={styles.identity}>
          {me.avatar?.body ? null : u.photo_url ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img src={u.photo_url} alt="" width={72} height={72} className={styles.photo} />
          ) : (
            <span className={styles.photo} aria-hidden>
              {u.first_name.slice(0, 1)}
            </span>
          )}
          <div className={styles.names}>
            <h1 id="profile-name">{u.first_name}</h1>
            <p className={styles.levelLine}>
              <span className={styles.level}>{fmt(d.auth.level, { n: p.level })}</span>
              <span className={styles.rankName}>{fmt(d.game.rank, { r: p.rank })}</span>
              {u.founder && <span className={styles.founder}>{d.profile.founder}</span>}
              {me.tier !== "free" && <span className={styles[me.tier]}>{d.tiers[me.tier]}</span>}
            </p>
          </div>
        </div>
        <div className={styles.xp}>
          <div className={styles.xpLine}>
            <span>{fmt(d.game.xp, { a: num(p.xp_into), b: num(p.xp_next) })}</span>
            <span>{fmt(d.profile.xpToNext, { n: num(p.xp_next - p.xp_into) })}</span>
          </div>
          <span
            className={styles.xpBar}
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={p.xp_next}
            aria-valuenow={p.xp_into}
            aria-label="XP"
          >
            <span style={{ width: pct + "%" }} />
          </span>
          <p className={styles.since}>{fmt(d.profile.since, { t: since })}</p>
          <p className={styles.links}>
            <Link href="/wardrobe" className="btn btn-quiet">
              {d.avatar.wardrobe}
            </Link>
            <Link href="/shop" className="btn btn-quiet">
              {d.avatar.shop}
            </Link>
            <button type="button" className={`btn btn-quiet ${styles.logout}`} onClick={logout}>
              {d.auth.logout}
            </button>
          </p>
        </div>
      </section>

      <dl className={styles.stats}>
        <Stat label={d.profile.episodes} value={num(p.stats.episodes)} />
        <Stat label={d.profile.hours} value={p.stats.hours.toLocaleString(d.locale)} />
        <Stat label={d.profile.finished} value={num(p.stats.anime_finished)} />
        <Stat label={d.profile.questsDone} value={num(p.stats.quests_done)} />
      </dl>

      <div className={styles.columns}>
        <section className={`panel ${styles.block}`} aria-labelledby="genres-title">
          <h2 id="genres-title">{d.profile.genres}</h2>
          {p.genres.length === 0 ? (
            <p className={styles.muted}>{d.profile.genresEmpty}</p>
          ) : p.genres.length >= 3 ? (
            <GenreRadar genres={p.genres} lang={d.lang} />
          ) : (
            <GenreBars genres={p.genres} lang={d.lang} />
          )}
        </section>
        <section className={`panel ${styles.block}`} aria-labelledby="finished-title">
          <h2 id="finished-title">{d.profile.finishedTitle}</h2>
          {p.finished.length === 0 ? (
            <p className={styles.muted}>{d.profile.finishedEmpty}</p>
          ) : (
            <ul className={styles.finished}>
              {p.finished.map((a) => (
                <li key={a.id}>
                  <Link href={`/anime/${a.slug}`}>
                    {a.poster_url ? (
                      // eslint-disable-next-line @next/next/no-img-element
                      <img src={a.poster_url} alt="" loading="lazy" />
                    ) : (
                      <span className={styles.noPoster} aria-hidden />
                    )}
                    <span>{title(a, d.lang)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
          <p className={styles.muted}>{fmt(d.profile.streakBest, { n: p.streak.best })}</p>
        </section>
      </div>

      <FollowedStudios />
      <Referral />
    </div>
  );
}

/** The studios the user follows (GET /me/follows). */
function FollowedStudios() {
  const d = useDict();
  const [f, setF] = useState<MyFollows | null>(null);
  useEffect(() => {
    api<MyFollows>("/me/follows")
      .then(setF)
      .catch(() => {});
  }, []);
  if (!f) return null;
  return (
    <section className={`panel ${styles.block}`} aria-labelledby="studios-title">
      <h2 id="studios-title">{d.studios.mine}</h2>
      {f.studios.length === 0 ? (
        <p className={styles.muted}>
          {d.studios.mineEmpty} <Link href="/studios">{d.studios.all}</Link>
        </p>
      ) : (
        <ul className={styles.studios}>
          {f.studios.map((s) => (
            <li key={s.id}>
              <Link href={`/studios/${s.slug}`}>
                {s.name}
                {s.verified ? " ✓" : ""}
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className={`panel ${styles.stat}`}>
      <dt>{label}</dt>
      <dd>{value}</dd>
    </div>
  );
}

type GenreRow = Profile["genres"][number];

function genreName(g: GenreRow, lang: string) {
  return lang === "ru" ? g.name_ru : g.name_uz;
}

/** Completed episodes per genre on a radar: the shape of a viewer's taste. */
function GenreRadar({ genres, lang }: { genres: GenreRow[]; lang: string }) {
  const n = genres.length;
  const top = Math.max(...genres.map((g) => g.episodes));
  const c = 150;
  const r = 92;
  const at = (i: number, k: number) => {
    const a = -Math.PI / 2 + (i * 2 * Math.PI) / n;
    return [c + Math.cos(a) * r * k, c + Math.sin(a) * r * k] as const;
  };
  const ring = (k: number) =>
    genres
      .map((_, i) => at(i, k))
      .map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`)
      .join(" ");
  const shape = genres
    .map((g, i) => at(i, 0.15 + (0.85 * g.episodes) / top))
    .map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`)
    .join(" ");
  return (
    <figure className={styles.radar}>
      <svg viewBox="0 0 300 300" role="img" aria-labelledby="radar-desc">
        <desc id="radar-desc">{genres.map((g) => `${genreName(g, lang)}: ${g.episodes}`).join(", ")}</desc>
        {[0.33, 0.66, 1].map((k) => (
          <polygon key={k} points={ring(k)} className={styles.radarRing} />
        ))}
        {genres.map((_, i) => {
          const [x, y] = at(i, 1);
          return <line key={i} x1={c} y1={c} x2={x} y2={y} className={styles.radarAxis} />;
        })}
        <polygon points={shape} className={styles.radarShape} />
        {genres.map((g, i) => {
          const [x, y] = at(i, 1.2);
          const anchor = Math.abs(x - c) < 8 ? "middle" : x > c ? "start" : "end";
          return (
            <text key={g.slug} x={x} y={y + 4} textAnchor={anchor} className={styles.radarLabel}>
              {genreName(g, lang)}
            </text>
          );
        })}
      </svg>
    </figure>
  );
}

function GenreBars({ genres, lang }: { genres: GenreRow[]; lang: string }) {
  const top = Math.max(...genres.map((g) => g.episodes));
  return (
    <ul className={styles.bars}>
      {genres.map((g) => (
        <li key={g.slug}>
          <span>{genreName(g, lang)}</span>
          <span className={styles.barTrack}>
            <span style={{ width: `${(g.episodes / top) * 100}%` }} />
          </span>
          <span className={styles.barNum}>{g.episodes}</span>
        </li>
      ))}
    </ul>
  );
}

const noSubscribe = () => () => {};

/** The invite link with its rules and counts. */
function Referral() {
  const d = useDict();
  const { telegramBot } = useViewer();
  const [info, setInfo] = useState<ReferralInfo | null>(null);
  const [copied, setCopied] = useState(false);
  const origin = useSyncExternalStore(
    noSubscribe,
    () => window.location.origin,
    () => "",
  );
  useEffect(() => {
    api<ReferralInfo>("/me/referral")
      .then(setInfo)
      .catch(() => undefined);
  }, []);
  if (!info || !origin) return null;
  const link = `${origin}/?ref=${info.code}`;
  return (
    <section className={`panel ${styles.referral}`} aria-labelledby="ref-title">
      <h2 id="ref-title">{d.referral.title}</h2>
      <p>{fmt(d.referral.lead, { n: info.min_episodes })}</p>
      <div className={styles.refRewards}>
        <div>
          <p className={styles.refWho}>{d.referral.you}</p>
          <RewardChips reward={info.inviter} d={d} label={d.referral.you} />
        </div>
        <div>
          <p className={styles.refWho}>{d.referral.friend}</p>
          <RewardChips reward={info.friend} d={d} label={d.referral.friend} />
        </div>
      </div>
      {info.bonus_friends > 0 && info.bonus_days > 0 && (
        <p className={styles.muted}>
          {fmt(d.referral.bonus, { n: info.bonus_friends, d: info.bonus_days, left: info.to_bonus })}
        </p>
      )}
      <label className={styles.refLabel} htmlFor="ref-link">
        {d.referral.link}
      </label>
      <div className={styles.refRow}>
        <input id="ref-link" readOnly value={link} onFocus={(e) => e.currentTarget.select()} />
        <button
          type="button"
          className="btn"
          onClick={() => {
            navigator.clipboard
              ?.writeText(link)
              .then(() => {
                setCopied(true);
                setTimeout(() => setCopied(false), 2000);
              })
              .catch(() => undefined);
          }}
        >
          {copied ? d.referral.copied : d.referral.copy}
        </button>
      </div>
      {telegramBot && (
        <p className={styles.muted}>
          {d.referral.botLink}{" "}
          <a className={styles.refBot} href={`https://t.me/${telegramBot}?start=ref_${info.code}`}>
            t.me/{telegramBot}?start=ref_{info.code}
          </a>
        </p>
      )}
      <p className={styles.muted}>{fmt(d.referral.counts, { q: info.qualified, p: info.pending })}</p>
    </section>
  );
}
