"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { api } from "@/lib/client";
import type { Dict } from "@/lib/i18n";
import type { Balances, Energy, Me, Plans, Rewards } from "@/lib/types";
import { MAX_TOASTS, rewardToasts, Toasts, type ToastItem, type Tone } from "./Toasts";

const REF_KEY = "tsv2_ref";
const TOAST_MS = 4500;

/** The referral code a visitor arrived with (?ref=), kept until they sign in. */
export function storedRef(): string {
  try {
    return localStorage.getItem(REF_KEY) ?? "";
  } catch {
    return "";
  }
}

export function clearStoredRef() {
  try {
    localStorage.removeItem(REF_KEY);
  } catch {
    /* storage unavailable */
  }
}

const DictContext = createContext<Dict | null>(null);

export function useDict(): Dict {
  const d = useContext(DictContext);
  if (!d) throw new Error("useDict outside Providers");
  return d;
}

type Viewer = {
  /** null until the first /me answer arrives. */
  me: Me | null;
  telegramBot: string;
  refresh: () => Promise<Me | null>;
  /** Makes sure a signed-out visitor has a guest identity (and energy). */
  ensureGuest: () => Promise<Me | null>;
  setEnergy: (e: Energy) => void;
  setWallet: (b: Balances) => void;
  logout: () => Promise<void>;
  /** Prices and limits (GET /plans), loaded once on first use. */
  plans: () => Promise<Plans | null>;
  /** Shows what an action paid as toasts and refreshes the HUD. */
  celebrate: (r: Rewards | null | undefined) => void;
  /** Shows one popup (a saved outfit, a purchase). */
  toast: (text: string, tone?: Tone) => void;
};

const ViewerContext = createContext<Viewer | null>(null);

export function useViewer(): Viewer {
  const v = useContext(ViewerContext);
  if (!v) throw new Error("useViewer outside Providers");
  return v;
}

export function Providers({ dict, children }: { dict: Dict; children: React.ReactNode }) {
  const [me, setMe] = useState<Me | null>(null);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const toastSeq = useRef(0);
  const [telegramBot, setTelegramBot] = useState("");
  const guestRequest = useRef<Promise<Me | null> | null>(null);

  const refresh = useCallback(async () => {
    try {
      const m = await api<Me>("/me");
      setMe(m);
      return m;
    } catch {
      return null;
    }
  }, []);

  const ensureGuest = useCallback(async () => {
    if (me && (me.user || me.energy)) return me;
    guestRequest.current ??= api<Me>("/guest", { method: "POST" })
      .then((m) => {
        setMe(m);
        return m;
      })
      .catch(() => null)
      .finally(() => {
        guestRequest.current = null;
      });
    return guestRequest.current;
  }, [me]);

  const setEnergy = useCallback((energy: Energy) => {
    setMe((m) => (m ? { ...m, energy } : { user: null, guest: true, tier: "free", energy }));
  }, []);

  const setWallet = useCallback((wallet: Balances) => {
    setMe((m) => (m?.user ? { ...m, wallet } : m));
  }, []);

  const plansRequest = useRef<Promise<Plans | null> | null>(null);
  const plans = useCallback(() => {
    plansRequest.current ??= api<Plans>("/plans").catch(() => {
      plansRequest.current = null;
      return null;
    });
    return plansRequest.current;
  }, []);

  const dismiss = useCallback((id: number) => setToasts((ts) => ts.filter((t) => t.id !== id)), []);

  const show = useCallback(
    (list: Omit<ToastItem, "id">[]) => {
      const items = list.map((t) => ({ ...t, id: ++toastSeq.current }));
      setToasts((ts) => [...ts, ...items].slice(-MAX_TOASTS));
      for (const t of items) setTimeout(() => dismiss(t.id), TOAST_MS);
    },
    [dismiss],
  );

  const toast = useCallback((text: string, tone: Tone = "info") => show([{ text, tone }]), [show]);

  const celebrate = useCallback(
    (r: Rewards | null | undefined) => {
      if (!r) return;
      const items = rewardToasts(r, dict, dict.lang);
      if (items.length === 0) return;
      show(items);
      void refresh();
    },
    [dict, show, refresh],
  );

  const logout = useCallback(async () => {
    await api("/auth/logout", { method: "POST" }).catch(() => undefined);
    await refresh();
  }, [refresh]);

  useEffect(() => {
    // Initial load of who is watching; state is set once the requests resolve.
    let alive = true;
    api<Me>("/me")
      .then((m) => alive && setMe(m))
      .catch(() => alive && setMe({ user: null, guest: true, tier: "free", energy: null }));
    // Remember an invite code until the visitor signs in with Telegram.
    const ref = new URLSearchParams(window.location.search).get("ref");
    if (ref && /^[a-z0-9]{4,32}$/.test(ref)) {
      try {
        localStorage.setItem(REF_KEY, ref);
      } catch {
        /* storage unavailable */
      }
    }
    api<{ telegram_bot?: string }>("/meta")
      .then((m) => alive && setTelegramBot(m.telegram_bot ?? ""))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, []);

  // Refetch when the next energy point is due, so every gauge ticks up.
  const nextAt = me?.energy?.unlimited ? null : me?.energy?.next_at;
  useEffect(() => {
    if (!nextAt) return;
    const ms = new Date(nextAt).getTime() - Date.now() + 1000;
    const t = setTimeout(refresh, Math.max(ms, 1000));
    return () => clearTimeout(t);
  }, [nextAt, refresh]);

  const viewer = useMemo<Viewer>(
    () => ({ me, telegramBot, refresh, ensureGuest, setEnergy, setWallet, logout, plans, celebrate, toast }),
    [me, telegramBot, refresh, ensureGuest, setEnergy, setWallet, logout, plans, celebrate, toast],
  );

  return (
    <DictContext.Provider value={dict}>
      <ViewerContext.Provider value={viewer}>
        {children}
        <Toasts items={toasts} onDismiss={dismiss} />
      </ViewerContext.Provider>
    </DictContext.Provider>
  );
}
