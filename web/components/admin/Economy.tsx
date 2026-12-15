"use client";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { can, type ConfigLogRow, type ConfigRow, qs, useLoad } from "@/lib/admin";
import { fmt } from "@/lib/i18n";
import { useSession } from "./Shell";
import { Badge, ErrorBox, JsonText, Loading, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

type Config = { items: ConfigRow[]; problems: string[] };

export function Economy() {
  const a = useAdminDict();
  const f = useFormat();
  const { role } = useSession();
  const config = useLoad<Config>("/admin/config");
  const [filter, setFilter] = useState("");
  const [logKey, setLogKey] = useState("");
  const log = useLoad<{ items: ConfigLogRow[] }>(`/admin/config/log${qs({ key: logKey })}`);
  const reloadLog = log.reload;

  const shown = (config.data?.items ?? []).filter((r) => !filter || r.key.includes(filter.trim()));

  return (
    <>
      <div className={s.head}>
        <div>
          <h1>{a.nav.economy}</h1>
          <p className={s.sub}>{a.eco.hint}</p>
        </div>
      </div>
      <ErrorBox error={config.error} onRetry={config.reload} />
      {config.data && config.data.problems.length > 0 && (
        <div className={s.error} role="alert">
          <strong>{a.eco.problems}</strong>
          <ul>
            {config.data.problems.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ul>
        </div>
      )}
      {!config.data && config.loading && <Loading />}
      {config.data && (
        <section className={`panel ${s.box}`}>
          <label className={s.field}>
            {a.eco.filter}
            <input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="energy." />
          </label>
          <div className={s.scroll}>
            <table className={s.table}>
              <tbody>
                {shown.map((r) => (
                  <ConfigLine
                    key={r.key}
                    row={r}
                    locked={r.money && !can.money(role)}
                    onSaved={(next) => {
                      config.setData(next);
                      reloadLog();
                    }}
                    onHistory={() => setLogKey(r.key)}
                  />
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      <section className={`panel ${s.box}`}>
        <div className={s.head}>
          <h2>{a.eco.log}</h2>
          {logKey && (
            <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setLogKey("")}>
              <span className={s.mono}>{logKey}</span> ✕
            </button>
          )}
        </div>
        <ErrorBox error={log.error} onRetry={log.reload} />
        {log.data && log.data.items.length === 0 && <p className={s.muted}>{a.common.empty}</p>}
        {log.data && log.data.items.length > 0 && (
          <div className={s.scroll}>
            <table className={s.table}>
              <thead>
                <tr>
                  <th>{a.audit.when}</th>
                  <th>{a.eco.by}</th>
                  <th>{a.studios.slug}</th>
                  <th>{a.eco.oldValue}</th>
                  <th>{a.eco.newValue}</th>
                </tr>
              </thead>
              <tbody>
                {log.data.items.map((e) => (
                  <tr key={e.id}>
                    <td>{f.dateTime(e.created_at)}</td>
                    <td>{e.first_name ?? (e.username ? `@${e.username}` : "—")}</td>
                    <td className={s.mono}>{e.key}</td>
                    <td>
                      <JsonText value={e.old_value} />
                    </td>
                    <td>
                      <JsonText value={e.new_value} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  );
}

function ConfigLine({
  row,
  locked,
  onSaved,
  onHistory,
}: {
  row: ConfigRow;
  locked: boolean;
  onSaved: (c: Config) => void;
  onHistory: () => void;
}) {
  const a = useAdminDict();
  const f = useFormat();
  const act = useAction();
  const [text, setText] = useState<string | null>(null);
  const [parseError, setParseError] = useState("");

  const save = async () => {
    if (text === null) return;
    let value: unknown;
    try {
      value = JSON.parse(text);
    } catch (e) {
      setParseError(fmt(a.eco.badJson, { message: (e as Error).message }));
      return;
    }
    setParseError("");
    const out = await act.call(() =>
      api<Config>(`/admin/config/${encodeURIComponent(row.key)}`, { method: "PUT", body: { value } }),
    );
    if (out) {
      setText(null);
      onSaved(out);
    }
  };

  return (
    <tr>
      <td style={{ width: "40%" }}>
        <div className={s.mono}>{row.key}</div>
        <div className={s.hint}>{row.description}</div>
        <div className={s.row}>
          {row.money && <Badge tone="amber">{a.eco.money}</Badge>}
          <span className={s.hint}>{f.dateTime(row.updated_at)}</span>
        </div>
      </td>
      <td>
        {text === null ? (
          <JsonText value={row.value} />
        ) : (
          <form
            className={s.form}
            onSubmit={(e) => {
              e.preventDefault();
              save();
            }}
          >
            <label className={s.field}>
              <span className="sr-only">{row.key}</span>
              <textarea
                className="code"
                rows={Math.min(12, text.split("\n").length + 1)}
                value={text}
                onChange={(e) => setText(e.target.value)}
                spellCheck={false}
              />
            </label>
            {parseError && <p className={s.error}>{parseError}</p>}
            <ErrorBox error={act.error} />
            <div className={s.row}>
              <button type="submit" className={`btn ${s.small}`} disabled={act.busy}>
                {a.common.save}
              </button>
              <button
                type="button"
                className={`btn btn-quiet ${s.small}`}
                onClick={() => {
                  setText(null);
                  setParseError("");
                  act.reset();
                }}
              >
                {a.common.cancel}
              </button>
            </div>
          </form>
        )}
      </td>
      <td>
        <div className={s.row}>
          {text === null && !locked && (
            <button
              type="button"
              className={`btn btn-quiet ${s.small}`}
              onClick={() => setText(JSON.stringify(row.value, null, 2))}
            >
              {a.common.edit}
            </button>
          )}
          <button type="button" className={`btn btn-quiet ${s.small}`} onClick={onHistory} aria-label={a.eco.log}>
            ⟲
          </button>
        </div>
      </td>
    </tr>
  );
}
