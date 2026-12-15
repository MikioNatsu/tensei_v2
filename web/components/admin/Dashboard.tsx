"use client";
import Link from "next/link";
import { useState } from "react";
import { useAdminDict } from "@/lib/admin-i18n";
import { can, type Overview, qs, useLoad } from "@/lib/admin";
import { fmt, som, title } from "@/lib/i18n";
import { useDict } from "../providers";
import { sectionHref, useSession } from "./Shell";
import { ErrorBox, LineChart, Loading, Tile, useFormat } from "./ui";
import s from "./admin.module.css";

const PERIODS = [7, 14, 30, 90];

export function Dashboard() {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const { role } = useSession();
  const [days, setDays] = useState(14);
  const { data, error, loading, reload } = useLoad<Overview>(`/admin/overview${qs({ days })}`);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.dashboard}</h1>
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
      <ErrorBox error={error} onRetry={reload} />
      {!data && loading && <Loading />}
      {data && (
        <>
          <dl className={s.tiles}>
            <Tile label={a.dash.users} value={f.n(data.totals.users)} tone="cyan" />
            <Tile label={a.dash.premium} value={f.n(data.totals.premium)} tone="premium" />
            <Tile label={a.dash.vip} value={f.n(data.totals.vip)} tone="amber" />
            <Tile label={a.dash.botUsers} value={f.n(data.totals.bot_users)} />
            <Tile label={a.dash.banned} value={f.n(data.totals.banned)} tone="sakura" />
            <Tile label={a.dash.anime} value={f.n(data.totals.anime)} />
            <Tile label={a.dash.episodes} value={f.n(data.totals.episodes)} />
            <Tile label={a.dash.transcoding} value={f.n(data.totals.transcoding)} tone="mint" />
          </dl>

          {data.revenue && can.money(role) && (
            <section className={`panel ${s.box}`}>
              <h2>{a.dash.revenue}</h2>
              <dl className={s.tiles}>
                <Tile label={a.dash.revenue} value={som(data.revenue.som_period, d)} tone="neon" />
                <Tile label={a.dash.paid} value={f.n(data.revenue.paid_period)} tone="mint" />
                <Tile label={a.dash.pending} value={f.n(data.revenue.pending)} tone="amber" />
              </dl>
              <LineChart
                days={data.series.map((x) => x.day)}
                lines={[
                  { label: a.dash.revenue, color: "var(--neon)", values: data.series.map((x) => x.revenue_som ?? 0) },
                ]}
                height={150}
              />
            </section>
          )}

          <div className={s.twoCol}>
            <section className={`panel ${s.box}`}>
              <h2>{a.dash.activity}</h2>
              <LineChart
                days={data.series.map((x) => x.day)}
                lines={[
                  { label: a.dash.active, color: "var(--cyan)", values: data.series.map((x) => x.active) },
                  { label: a.dash.signups, color: "var(--sakura)", values: data.series.map((x) => x.signups) },
                  { label: a.dash.energyWall, color: "var(--amber)", values: data.series.map((x) => x.energy_wall) },
                ]}
              />
            </section>
            <section className={`panel ${s.box}`}>
              <h2>{a.dash.watching}</h2>
              <LineChart
                days={data.series.map((x) => x.day)}
                lines={[
                  { label: a.dash.starts, color: "var(--mint)", values: data.series.map((x) => x.starts) },
                  { label: a.dash.completes, color: "var(--premium)", values: data.series.map((x) => x.completes) },
                ]}
              />
            </section>
          </div>

          <section className={`panel ${s.box}`}>
            <h2>{a.dash.conversion}</h2>
            <p>
              {fmt(a.dash.conversionLine, {
                signups: f.n(data.conversion.signups),
                paid: f.n(data.conversion.paid),
                rate: f.pct(data.conversion.paid, data.conversion.signups),
              })}
            </p>
          </section>

          <div className={s.twoCol}>
            <section className={`panel ${s.box}`}>
              <h2>{a.dash.topAnime}</h2>
              {data.top_anime.length === 0 ? (
                <p className={s.muted}>{a.common.empty}</p>
              ) : (
                <div className={s.scroll}>
                  <table className={s.table}>
                    <thead>
                      <tr>
                        <th>{a.fadmin.anime}</th>
                        <th className={s.num}>{a.dash.starts}</th>
                        <th className={s.num}>{a.dash.completes}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {data.top_anime.map((t) => (
                        <tr key={t.id}>
                          <td>
                            <Link href={`/admin/catalog/${t.id}`}>{title(t, d.lang)}</Link>
                          </td>
                          <td className={s.num}>{f.n(t.starts)}</td>
                          <td className={s.num}>{f.n(t.completes)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
            <section className={`panel ${s.box}`}>
              <h2>{a.dash.cityAudio}</h2>
              {data.city_audio.length === 0 ? (
                <p className={s.muted}>{a.common.empty}</p>
              ) : (
                <div className={s.scroll}>
                  <table className={s.table}>
                    <thead>
                      <tr>
                        <th>{a.dash.audioGroup}</th>
                        <th className={s.num}>{a.dash.sessions}</th>
                        <th className={s.num}>{a.dash.avgSec}</th>
                        <th className={s.num}>{a.dash.medianSec}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {data.city_audio.map((g) => (
                        <tr key={g.audio_group}>
                          <td>{g.audio_group || a.common.none}</td>
                          <td className={s.num}>{f.n(g.sessions)}</td>
                          <td className={s.num}>{f.n(Math.round(g.avg_seconds))}</td>
                          <td className={s.num}>{f.n(Math.round(g.median_seconds))}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
          </div>

          <section className={`panel ${s.box}`}>
            <h2>{a.dash.busyNetworks}</h2>
            <p className={s.hint}>{a.dash.busyHint}</p>
            {data.busy_networks.length === 0 ? (
              <p className={s.muted}>{a.common.empty}</p>
            ) : (
              <div className={s.scroll}>
                <table className={s.table}>
                  <thead>
                    <tr>
                      <th>IP hash</th>
                      <th className={s.num}>{a.dash.guests}</th>
                      <th className={s.num}>{a.dash.clusters}</th>
                      <th>{a.dash.accounts}</th>
                      <th>{a.dash.lastAt}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.busy_networks.map((b) => (
                      <tr key={b.ip_hash}>
                        <td className={s.mono}>{b.ip_hash.slice(0, 12)}</td>
                        <td className={s.num}>{f.n(b.guests)}</td>
                        <td className={s.num}>{f.n(b.clusters)}</td>
                        <td>
                          <span className={s.row}>
                            {(b.user_ids ?? []).slice(0, 8).map((id) => (
                              <Link key={id} href={`/admin/users/${id}`}>
                                #{id}
                              </Link>
                            ))}
                          </span>
                        </td>
                        <td>{f.dateTime(b.last_at)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </>
      )}
    </>
  );
}

/** /admin: the dashboard, or for roles without it, links to their sections. */
export function AdminHome() {
  const a = useAdminDict();
  const { sections } = useSession();
  if (sections.includes("dashboard")) return <Dashboard />;
  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.title}</h1>
      </div>
      <div className={s.tiles}>
        {sections.map((sec) => (
          <Link key={sec} href={sectionHref[sec]} className={`panel ${s.box}`}>
            <h2>{a.nav[sec]}</h2>
          </Link>
        ))}
      </div>
    </>
  );
}
