"use client";

import { useEffect, useRef, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { clearStoredRef, storedRef, useDict, useViewer } from "./providers";

declare global {
  interface Window {
    __tenseiTelegramAuth?: (user: Record<string, unknown>) => void;
  }
}

/**
 * The Telegram Login Widget. The bot's domain must be set with BotFather
 * (/setdomain) to the site's host, or the widget refuses to load.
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
    <div>
      <div ref={box} />
      {error && <p role="alert">{error}</p>}
    </div>
  );
}
