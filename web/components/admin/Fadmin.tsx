"use client";
// /fadmin: what a dubbing studio's members see about their episodes.
import Link from "next/link";
import { useState } from "react";
import { useAdminDict } from "@/lib/admin-i18n";
import { type MyStudio, qs, type StudioStats, useLoad } from "@/lib/admin";
import { fmt, title } from "@/lib/i18n";
import { LoginButton } from "../Hud";
import { useDict, useViewer } from "../providers";
import { Members } from "./Studios";
import { Badge, ErrorBox, LineChart, Loading, Tile, useFormat } from "./ui";
import s from "./admin.module.css";

const PERIODS = [7, 30, 90];

/** Shows children to signed-in users; a login prompt to everyone else. */
export function SignedIn({ children }: { children: React.ReactNode }) {
  const a = useAdminDict();
  const { me } = useViewer();
  if (me === null) return <Loading />;
  if (!me.user) {
    return (
      <div className={s.center}>
        <p>{a.errors.login}</p>
        <LoginButton />
      </div>
    );
  }
  return <>{children}</>;
}

function Avatar({ url, name }: { url: string; name: string }) {
  if (!url) return null;
  // Studio avatars are external URLs set by staff; next/image would need
  // every host configured.
  // eslint-disable-next-line @next/next/no-img-element
  return <img src={url} alt="" width={48} height={48} style={{ borderRadius: 4 }} title={name} />;
}

export function StudioList() {
  const a = useAdminDict();
  const list = useLoad<{ items: MyStudio[] }>("/studio");

  return (
    <>
      <div className={s.head}>
        <h1>{a.fadmin.mine}</h1>
      </div>
      <ErrorBox error={list.error} onRetry={list.reload} />
      {!list.data && list.loading && <Loading />}
      {list.data && list.data.items.length === 0 && (
        <section className={`panel ${s.box}`}>
          <h2>{a.fadmin.noneTitle}</h2>
          <p className={s.muted}>{a.fadmin.noneBody}</p>
        </section>
      )}
      {list.data && list.data.items.length > 0 && (
        <div className={s.tiles}>
          {list.data.items.map((st) => (
            <Link key={st.id} href={`/fadmin/${st.id}`} className={`panel ${s.box}`}>
              <Avatar url={st.avatar_url} name={st.name} />
              <h2>{st.name}</h2>
              <span className={s.row}>
                <Badge>{a.studios.roles[st.member_role] ?? st.member_role}</Badge>
                {st.verified && <Badge tone="cyan">{a.studios.verified}</Badge>}
              </span>
            </Link>
          ))}
        </div>
      )}
    </>
  );
}

export function StudioView({ id }: { id: number }) {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const [days, setDays] = useState(30);
  const stats = useLoad<StudioStats>(id ? `/studio/${id}${qs({ days })}` : null);

  if (!id) return <p className={s.error}>{a.errors.not_found}</p>;
  if (stats.error && !stats.data) return <ErrorBox error={stats.error} onRetry={stats.reload} />;
  if (!stats.data) return <Loading />;
  const x = stats.data;
  const episodes = [...x.episodes].sort((p, q) => q.starts_period - p.starts_period || q.starts_total - p.starts_total);

  return (
    <>
      <div className={s.head}>
        <div>
          <Link href="/fadmin" className={s.sub}>
            ← {a.fadmin.back}
          </Link>
          <div className={s.row}>
            <Avatar url={x.studio.avatar_url} name={x.studio.name} />
            <h1>{x.studio.name}</h1>
            {x.studio.verified && <Badge tone="cyan">{a.studios.verified}</Badge>}
          </div>
          <p className={s.sub}>
            {fmt(a.fadmin.myRole, { role: a.studios.roles[x.my_role] ?? x.my_role })} · {f.day(x.from)} → {f.day(x.to)}
          </p>
        </div>
        <div className={s.row} role="group" aria-label={a.fadmin.period}>
          {PERIODS.map((n) => (
            <button
              key={n}
              type="button"
              className={`btn ${n === days ? "" : "btn-quiet"} ${s.small}`}
              aria-pressed={n === days}
              onClick={() => setDays(n)}
            >
              {fmt(a.dash.days, { n })}
            </button>
          ))}
        </div>
      </div>
      {stats.error && <ErrorBox error={stats.error} onRetry={stats.reload} />}

      <dl className={s.tiles}>
        <Tile label={a.fadmin.viewersPeriod} value={f.n(x.viewers.viewers_period)} tone="cyan" />
        <Tile label={a.fadmin.viewers} value={f.n(x.viewers.viewers)} />
        <Tile label={a.fadmin.starts} value={f.n(x.totals.starts)} tone="mint" />
        <Tile label={a.fadmin.completes} value={f.n(x.totals.completes)} tone="premium" />
        <Tile label={a.fadmin.completion} value={f.pct(x.totals.completes, x.totals.starts)} />
        <Tile label={a.fadmin.published} value={f.n(x.totals.published)} tone="amber" />
      </dl>

      <section className={`panel ${s.box}`}>
        <h2>{a.fadmin.perDay}</h2>
        <LineChart
          days={x.series.map((p) => p.day)}
          lines={[
            { label: a.fadmin.starts, color: "var(--mint)", values: x.series.map((p) => p.starts) },
            { label: a.fadmin.completes, color: "var(--premium)", values: x.series.map((p) => p.completes) },
          ]}
        />
      </section>

      <section className={`panel ${s.box}`}>
        <h2>{a.studios.episodes}</h2>
        {episodes.length === 0 ? (
          <p className={s.muted}>{a.common.empty}</p>
        ) : (
          <div className={s.scroll}>
            <table className={s.table}>
              <thead>
                <tr>
                  <th>{a.fadmin.anime}</th>
                  <th className={s.num}>{a.fadmin.episode}</th>
                  <th>{a.catalog.releasedAt}</th>
                  <th className={s.num}>
                    {a.fadmin.starts} · {a.fadmin.inPeriod}
                  </th>
                  <th className={s.num}>
                    {a.fadmin.completes} · {a.fadmin.inPeriod}
                  </th>
                  <th className={s.num}>
                    {a.fadmin.starts} · {a.fadmin.allTime}
                  </th>
                  <th className={s.num}>{a.fadmin.completion}</th>
                </tr>
              </thead>
              <tbody>
                {episodes.map((e) => (
                  <tr key={e.id}>
                    <td>
                      <Link href={`/anime/${e.anime_slug}`}>{title(e, d.lang)}</Link>
                      {e.status !== "published" && (
                        <>
                          {" "}
                          <Badge>{a.catalog.draft}</Badge>
                        </>
                      )}
                    </td>
                    <td className={s.num}>{e.number}</td>
                    <td>{f.date(e.released_at)}</td>
                    <td className={s.num}>{f.n(e.starts_period)}</td>
                    <td className={s.num}>{f.n(e.completes_period)}</td>
                    <td className={s.num}>{f.n(e.starts_total)}</td>
                    <td className={s.num}>{f.pct(e.completes_total, e.starts_total)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className={`panel ${s.box}`}>
        <h2>{a.fadmin.members}</h2>
        <Members base={`/studio/${x.studio.id}`} canEdit={x.my_role === "owner"} />
      </section>
    </>
  );
}
