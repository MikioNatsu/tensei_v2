"use client";
// Yuuki Café: a chat with Yuuki. The API keeps the history and the daily
// question limit; a question only counts when Yuuki answers.
import { Fragment, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { api, ApiFailure } from "@/lib/client";
import { fmt, num, type Dict } from "@/lib/i18n";
import { timeOnly } from "@/lib/time";
import type { YuukiMessage, YuukiReply, YuukiState } from "@/lib/types";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import styles from "./Cafe.module.css";

const LINK = /(https?:\/\/[^\s<>()]+[^\s<>().,!?:;"'»]|t\.me\/[A-Za-z0-9_]{3,})/g;

/** Plain text with line breaks; links become anchors (same-site ones stay in the tab). */
function Rich({ text }: { text: string }) {
  const out: ReactNode[] = [];
  let last = 0;
  let i = 0;
  for (const m of text.matchAll(LINK)) {
    const at = m.index ?? 0;
    if (at > last) out.push(text.slice(last, at));
    const raw = m[0];
    const href = raw.startsWith("http") ? raw : "https://" + raw;
    let local = "";
    try {
      const u = new URL(href);
      if (u.host === window.location.host) local = u.pathname + u.search;
    } catch {
      /* not a URL: shown as text below */
    }
    out.push(
      local ? (
        <a key={i++} href={local}>
          {raw}
        </a>
      ) : (
        <a key={i++} href={href} target="_blank" rel="noopener noreferrer nofollow">
          {raw}
        </a>
      ),
    );
    last = at + raw.length;
  }
  if (last < text.length) out.push(text.slice(last));
  return <>{out}</>;
}

function errorText(e: unknown, d: Dict): string {
  if (e instanceof ApiFailure) {
    const details = (e.error.details ?? {}) as Record<string, number>;
    const msg = d.cafe.errors[e.error.code];
    if (msg) return fmt(msg, { n: details.limit ?? details.max_length ?? "" });
  }
  return d.cafe.errors.generic;
}

export function Cafe() {
  const d = useDict();
  const { me, celebrate, toast } = useViewer();
  const signedIn = !!me?.user;
  const [state, setState] = useState<YuukiState | null>(null);
  const [failed, setFailed] = useState(false);
  const [text, setText] = useState("");
  const [pending, setPending] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [older, setOlder] = useState(false);
  const log = useRef<HTMLOListElement>(null);
  const stick = useRef(true); // keep the newest message in view

  useEffect(() => {
    if (!signedIn) return;
    let live = true;
    api<YuukiState>("/yuuki")
      .then((s) => live && (setState(s), setFailed(false)))
      .catch(() => live && setFailed(true));
    return () => {
      live = false;
    };
  }, [signedIn]);

  useEffect(() => {
    const el = log.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [state?.messages.length, pending]);

  const loadOlder = useCallback(async () => {
    const first = state?.messages[0];
    if (!first || older) return;
    setOlder(true);
    stick.current = false;
    try {
      const page = await api<YuukiState>(`/yuuki?before=${first.id}`);
      setState((s) => s && { ...s, more: page.more, messages: [...page.messages, ...s.messages] });
    } catch (e) {
      toast(errorText(e, d));
    } finally {
      setOlder(false);
    }
  }, [state, older, toast, d]);

  const send = async (message: string) => {
    const body = message.trim();
    if (!body || pending !== null || !state) return;
    setPending(body);
    setError("");
    setText("");
    stick.current = true;
    try {
      const r = await api<YuukiReply>("/yuuki/chat", { method: "POST", body: { message: body, lang: d.lang } });
      setState((s) => s && { ...s, used: r.used, limit: r.limit, messages: [...s.messages, r.question, r.answer] });
      celebrate(r.rewards);
    } catch (e) {
      setText(body); // keep what they wrote so they can send it again
      setError(errorText(e, d));
      if (e instanceof ApiFailure && e.error.code === "yuuki_limit") {
        setState((s) => s && { ...s, used: s.limit });
      }
    } finally {
      setPending(null);
    }
  };

  const clear = async () => {
    if (!window.confirm(d.cafe.clearConfirm)) return;
    try {
      await api("/yuuki", { method: "DELETE" });
      setState((s) => s && { ...s, messages: [], more: false });
    } catch (e) {
      toast(errorText(e, d));
    }
  };

  if (me && !signedIn) {
    return (
      <div className={`panel ${styles.gate}`}>
        <p>{d.cafe.login}</p>
        <LoginButton />
      </div>
    );
  }
  if (failed) return <p className={styles.note}>{d.cafe.errors.generic}</p>;
  if (!state) return <div className={styles.skeleton} aria-hidden />;
  if (!state.enabled) return <p className={`panel ${styles.gate}`}>{d.cafe.off}</p>;

  const left = Math.max(0, state.limit - state.used);
  const empty = state.messages.length === 0 && pending === null;

  return (
    <section className={`panel ${styles.chat}`} aria-label={d.cafe.title}>
      <header className={styles.bar}>
        <span className={styles.yuuki} aria-hidden>
          ユ
        </span>
        <div className={styles.quota} aria-live="polite">
          <strong>{left > 0 ? fmt(d.cafe.left, { n: num(left) }) : d.cafe.none}</strong>
          <span>{fmt(d.cafe.resets, { t: timeOnly(state.resets_at, d.locale) })}</span>
        </div>
        {state.messages.length > 0 && (
          <button type="button" className="btn btn-quiet" onClick={clear}>
            {d.cafe.clear}
          </button>
        )}
      </header>

      <ol className={styles.log} ref={log} aria-live="polite">
        {state.more && (
          <li className={styles.older}>
            <button type="button" className="btn btn-quiet" disabled={older} onClick={loadOlder}>
              {d.cafe.more}
            </button>
          </li>
        )}
        {empty && (
          <li className={styles.msg} data-role="assistant">
            <p>{d.cafe.hello}</p>
          </li>
        )}
        {state.messages.map((m: YuukiMessage) => (
          <li key={m.id} className={styles.msg} data-role={m.role}>
            <p>
              <Rich text={m.body} />
            </p>
            <time dateTime={m.created_at}>{timeOnly(m.created_at, d.locale)}</time>
          </li>
        ))}
        {pending !== null && (
          <Fragment>
            <li className={styles.msg} data-role="user">
              <p>{pending}</p>
            </li>
            <li className={`${styles.msg} ${styles.typing}`} data-role="assistant">
              <p>{d.cafe.thinking}</p>
            </li>
          </Fragment>
        )}
      </ol>

      {empty && left > 0 && (
        <div className={styles.tips}>
          {d.cafe.tips.map((t) => (
            <button key={t} type="button" className={styles.tip} onClick={() => void send(t)}>
              {t}
            </button>
          ))}
        </div>
      )}

      <form
        className={styles.composer}
        onSubmit={(e) => {
          e.preventDefault();
          void send(text);
        }}
      >
        <textarea
          value={text}
          rows={2}
          maxLength={state.max_length}
          placeholder={d.cafe.placeholder}
          aria-label={d.cafe.placeholder}
          disabled={left === 0}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              void send(text);
            }
          }}
        />
        <button type="submit" className="btn" disabled={pending !== null || left === 0 || !text.trim()}>
          {d.cafe.send}
        </button>
      </form>
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
      {left === 0 && me?.tier !== "vip" && <p className={styles.note}>{d.cafe.upgrade}</p>}
    </section>
  );
}
