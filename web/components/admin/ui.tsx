"use client";
// Small building blocks shared by the staff panel and the studio pages.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ApiFailure } from "@/lib/client";
import { type AdminDict, useAdminDict } from "@/lib/admin-i18n";
import { failure } from "@/lib/admin";
import { fmt, num } from "@/lib/i18n";
import { useDict } from "../providers";
import s from "./admin.module.css";

/** A readable message for a failed call, in the site language. */
export function errText(a: AdminDict, e: ApiFailure): string {
  const code = e.error.code;
  if (code === "invalid") {
    const details = (e.error.details ?? {}) as { field?: string };
    return fmt(a.errors.invalid, { field: details.field ?? "?", message: e.error.message });
  }
  const known = (a.errors as Record<string, string>)[code];
  if (known && code !== "other") return known;
  if (e.status === 403) return a.errors.forbidden;
  if (e.status === 404) return a.errors.not_found;
  if (e.status === 0) return a.errors.network;
  return fmt(a.errors.other, { message: e.error.message });
}

export function ErrorBox({ error, onRetry }: { error: ApiFailure | null; onRetry?: () => void }) {
  const a = useAdminDict();
  if (!error) return null;
  return (
    <div className={s.error} role="alert">
      {errText(a, error)}{" "}
      {onRetry && (
        <button type="button" className={`btn btn-quiet ${s.small}`} onClick={onRetry}>
          {a.common.retry}
        </button>
      )}
    </div>
  );
}

export function Loading() {
  const a = useAdminDict();
  return (
    <p className={s.muted} role="status">
      {a.common.loading}
    </p>
  );
}

/**
 * Runs writes and remembers whether one is busy and how it failed. run()
 * resolves to true when the call succeeded; call() resolves to the answer, or
 * null when the call failed (use it only for calls that answer with JSON).
 */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiFailure | null>(null);
  const [done, setDone] = useState(false);
  const call = useCallback(async <T,>(fn: () => Promise<T>): Promise<T | null> => {
    setBusy(true);
    setError(null);
    setDone(false);
    try {
      const out = await fn();
      setDone(true);
      return out;
    } catch (e) {
      setError(failure(e));
      return null;
    } finally {
      setBusy(false);
    }
  }, []);
  const run = useCallback(
    async (fn: () => Promise<unknown>): Promise<boolean> => {
      let ok = false;
      await call(async () => {
        await fn();
        ok = true;
      });
      return ok;
    },
    [call],
  );
  const reset = useCallback(() => {
    setError(null);
    setDone(false);
  }, []);
  return { busy, error, done, run, call, reset };
}

/** Date and number formatting in the site language. */
export function useFormat() {
  const d = useDict();
  return useMemo(() => {
    const date = new Intl.DateTimeFormat(d.locale, { day: "numeric", month: "short", year: "numeric" });
    const dateTime = new Intl.DateTimeFormat(d.locale, {
      day: "numeric",
      month: "short",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
    });
    const day = new Intl.DateTimeFormat(d.locale, { day: "numeric", month: "short", timeZone: "UTC" });
    return {
      date: (iso: string | null | undefined) => (iso ? date.format(new Date(iso)) : "—"),
      dateTime: (iso: string | null | undefined) => (iso ? dateTime.format(new Date(iso)) : "—"),
      /** "2026-12-15" (a calendar day) -> "15 Dec". */
      day: (ymd: string) => day.format(new Date(`${ymd}T00:00:00Z`)),
      n: (v: number | null | undefined) => (v === null || v === undefined ? "—" : num(v)),
      pct: (part: number, whole: number) => (whole > 0 ? `${Math.round((part / whole) * 1000) / 10}%` : "—"),
    };
  }, [d.locale]);
}

export function Tile({ label, value, tone }: { label: string; value: string; tone?: string }) {
  return (
    <div className={s.tile} data-tone={tone}>
      <dt>{label}</dt>
      <dd>{value}</dd>
    </div>
  );
}

export function Badge({ children, tone }: { children: React.ReactNode; tone?: string }) {
  return (
    <span className={s.badge} data-tone={tone}>
      {children}
    </span>
  );
}

export function Pager({
  page,
  total,
  limit,
  onPage,
}: {
  page: number;
  total: number;
  limit: number;
  onPage: (p: number) => void;
}) {
  const a = useAdminDict();
  const pages = Math.max(1, Math.ceil(total / limit));
  return (
    <div className={s.pager}>
      <span>{fmt(a.common.total, { n: num(total) })}</span>
      {pages > 1 && (
        <>
          <button
            type="button"
            className={`btn btn-quiet ${s.small}`}
            disabled={page <= 1}
            onClick={() => onPage(page - 1)}
          >
            {a.common.prev}
          </button>
          <span>{fmt(a.common.page, { page, pages })}</span>
          <button
            type="button"
            className={`btn btn-quiet ${s.small}`}
            disabled={page >= pages}
            onClick={() => onPage(page + 1)}
          >
            {a.common.next}
          </button>
        </>
      )}
    </div>
  );
}

/** A modal form. Rendered only while open; Escape or the backdrop closes it. */
export function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  const a = useAdminDict();
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (el && !el.open) el.showModal();
    return () => el?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className={s.dialog}
      aria-label={title}
      onClose={onClose}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className={s.dialogBody}>
        <div className={s.head}>
          <h2>{title}</h2>
          <button type="button" className={`btn btn-quiet ${s.small}`} onClick={onClose}>
            {a.common.close}
          </button>
        </div>
        {children}
      </div>
    </dialog>
  );
}

export type Line = { label: string; color: string; values: number[] };

/**
 * A plain SVG line chart over days. Lines share one scale, so put numbers of
 * the same size together.
 */
export function LineChart({ days, lines, height = 180 }: { days: string[]; lines: Line[]; height?: number }) {
  const f = useFormat();
  const w = 640;
  const pad = { l: 40, r: 10, t: 10, b: 24 };
  const max = Math.max(1, ...lines.flatMap((l) => l.values));
  const x = (i: number) => pad.l + (days.length <= 1 ? 0 : (i / (days.length - 1)) * (w - pad.l - pad.r));
  const y = (v: number) => pad.t + (1 - v / max) * (height - pad.t - pad.b);
  const ticks = [0, Math.round(max / 2), max];
  const every = Math.max(1, Math.ceil(days.length / 7));
  return (
    <figure>
      <svg
        viewBox={`0 0 ${w} ${height}`}
        className={s.chart}
        role="img"
        aria-label={lines.map((l) => l.label).join(", ")}
      >
        {ticks.map((t) => (
          <g key={t}>
            <line x1={pad.l} x2={w - pad.r} y1={y(t)} y2={y(t)} stroke="var(--line)" strokeWidth={1} />
            <text x={pad.l - 6} y={y(t) + 4} textAnchor="end" fontSize="11" fill="var(--haze)">
              {num(t)}
            </text>
          </g>
        ))}
        {days.map((d, i) =>
          i % every === 0 ? (
            <text key={d} x={x(i)} y={height - 6} textAnchor="middle" fontSize="11" fill="var(--haze)">
              {f.day(d)}
            </text>
          ) : null,
        )}
        {lines.map((l) => (
          <polyline
            key={l.label}
            fill="none"
            stroke={l.color}
            strokeWidth={2.5}
            strokeLinejoin="round"
            points={l.values.map((v, i) => `${x(i)},${y(v)}`).join(" ")}
          >
            <title>{l.label}</title>
          </polyline>
        ))}
      </svg>
      <figcaption className={s.legend}>
        {lines.map((l) => (
          <span key={l.label}>
            <i style={{ background: l.color }} />
            {l.label}: {num(l.values.reduce((sum, v) => sum + v, 0))}
          </span>
        ))}
      </figcaption>
    </figure>
  );
}

/** A labelled input. */
export function Field({ label, children, wide }: { label: string; children: React.ReactNode; wide?: boolean }) {
  return (
    <label className={s.field} style={wide ? { gridColumn: "1 / -1" } : undefined}>
      {label}
      {children}
    </label>
  );
}

export function Check({
  label,
  checked,
  onChange,
}: {
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <label className={s.check}>
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      {label}
    </label>
  );
}

/** JSON for display: short values inline, objects pretty-printed. */
export function JsonText({ value }: { value: unknown }) {
  const text = typeof value === "string" ? JSON.stringify(value) : JSON.stringify(value, null, 1);
  return <span className={s.pre}>{text ?? "null"}</span>;
}
