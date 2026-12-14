"use client";

import { useEffect, useRef, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { clearStoredRef, storedRef, useDict, useViewer } from "./providers";
import styles from "./TelegramLogin.module.css";

declare global {
  interface Window {
    __tenseiTelegramAuth?: (user: Record<string, unknown>) => void;
  }
}

/**
 * The Telegram Login Widget. The bot's domain must be set with BotFather
 * (/setdomain) to the site's host, or the widget refuses to load. Below it,
 * login through the bot works where the widget does not (in-app browsers,
 * phones without a Telegram session in the browser).
 */
export function TelegramLogin({ onDone }: { onDone?: () => void }) {
  const d = useDict();
  const { telegramBot, refresh } = useViewer();
  const box = useRef<HTMLDivElement>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const el = box.current;
    if (!el || !telegramBot) return;
    window.__tenseiTelegramAuth = (user) => {
      // The invite code goes in the query: the body is exactly what Telegram signed.
      const ref = storedRef();
      api("/auth/telegram" + (ref ? "?ref=" + encodeURIComponent(ref) : ""), { method: "POST", body: user })
        .then(() => clearStoredRef())
        .then(() => refresh())
        .then(() => onDone?.())
        .catch((e: unknown) => setError(e instanceof ApiFailure ? d.auth.loginFailed : d.common.error));
    };
    const s = document.createElement("script");
    s.async = true;
    s.src = "https://telegram.org/js/telegram-widget.js?22";
    s.setAttribute("data-telegram-login", telegramBot);
    s.setAttribute("data-size", "large");
    s.setAttribute("data-radius", "4");
    s.setAttribute("data-request-access", "write");
    s.setAttribute("data-onauth", "__tenseiTelegramAuth(user)");
    el.replaceChildren(s);
    return () => {
      el.replaceChildren();
    };
  }, [telegramBot, refresh, onDone, d]);

  if (!telegramBot) return <p role="status">{d.auth.loginUnavailable}</p>;
  return (
    <div className={styles.login}>
      <div ref={box} className={styles.widget} />
      {error && <p role="alert">{error}</p>}
      <p className={styles.or}>
        <span>{d.auth.or}</span>
      </p>
      <BotLogin onDone={onDone} />
    </div>
  );
}

type Poll = { status: "pending" | "approved" | "denied" | "expired" };

/** How often the page asks whether the user confirmed in the bot. */
const POLL_MS = 2000;

/**
 * Login through the bot: the page asks the API for a t.me link, the user
 * confirms in the bot, and the page (polling) receives the session.
 */
function BotLogin({ onDone }: { onDone?: () => void }) {
  const d = useDict();
  const { refresh } = useViewer();
  const [link, setLink] = useState("");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);

  const start = async () => {
    setBusy(true);
    setNote("");
    try {
      const ref = storedRef();
      const res = await api<{ url: string }>("/auth/bot", { method: "POST", body: ref ? { ref } : {} });
      setLink(res.url);
    } catch (e) {
      setNote(e instanceof ApiFailure && e.status === 503 ? d.auth.loginUnavailable : d.common.error);
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (!link) return;
    let stopped = false;
    const timer = setInterval(async () => {
      try {
        const res = await api<Poll>("/auth/bot");
        if (stopped || res.status === "pending") return;
        stopped = true;
        clearInterval(timer);
        if (res.status === "approved") {
          clearStoredRef();
          await refresh();
          onDone?.();
          return;
        }
        setLink("");
        setNote(res.status === "denied" ? d.auth.botDenied : d.auth.botExpired);
      } catch (e) {
        if (stopped) return;
        if (e instanceof ApiFailure && e.status === 404) {
          stopped = true;
          clearInterval(timer);
          setLink("");
          setNote(d.auth.botExpired);
        }
        // Other failures (network) are retried on the next tick.
      }
    }, POLL_MS);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [link, refresh, onDone, d]);

  if (link) {
    return (
      <div className={styles.bot} aria-live="polite">
        <a className="btn" href={link} target="_blank" rel="noopener noreferrer">
          {d.auth.botOpen}
        </a>
        <p className={styles.waiting}>
          <span className={styles.dot} aria-hidden />
          {d.auth.botWaiting}
        </p>
      </div>
    );
  }
  return (
    <div className={styles.bot}>
      <button type="button" className="btn btn-quiet" onClick={start} disabled={busy}>
        {d.auth.botLogin}
      </button>
      <p className={styles.hint}>{d.auth.botHint}</p>
      {note && <p role="alert">{note}</p>}
    </div>
  );
}
