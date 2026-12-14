"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { fmt, num } from "@/lib/i18n";
import type { Payment } from "@/lib/types";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import styles from "./PaymentStatus.module.css";

const POLL_MS = 3000;

type View = { kind: "loading" } | { kind: "missing" } | { kind: "login" } | { kind: "payment"; p: Payment };

/**
 * Where InPay sends the buyer back. Polls the order (the API asks InPay each
 * time) until it is settled, then refreshes the HUD.
 */
export function PaymentStatus({ id }: { id: number }) {
  const d = useDict();
  const { me, refresh } = useViewer();
  const [polled, setView] = useState<View>({ kind: "loading" });
  const userId = me?.user?.id;
  const meReady = me !== null;

  useEffect(() => {
    if (!meReady || !id || !userId) return;
    let alive = true;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      try {
        const p = await api<Payment>(`/payments/${id}`);
        if (!alive) return;
        setView({ kind: "payment", p });
        if (p.status === "pending") timer = setTimeout(poll, POLL_MS);
        else if (p.status === "paid") refresh();
      } catch (e) {
        if (!alive) return;
        if (e instanceof ApiFailure && e.status === 404) setView({ kind: "missing" });
        else timer = setTimeout(poll, POLL_MS * 2);
      }
    };
    poll();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [id, userId, meReady, refresh]);

  const view: View = !id ? { kind: "missing" } : meReady && !userId ? { kind: "login" } : polled;
  if (view.kind === "loading") {
    return (
      <div className={styles.card} role="status">
        <span className={styles.spinner} aria-hidden />
        <span className="sr-only">{d.player.loading}</span>
      </div>
    );
  }
  if (view.kind === "login") {
    return (
      <div className={styles.card}>
        <h1>{d.payment.title}</h1>
        <p>{d.payment.login}</p>
        <LoginButton />
      </div>
    );
  }
  if (view.kind === "missing") {
    return (
      <div className={styles.card}>
        <h1>{d.payment.notFound}</h1>
        <Link href="/premium" className="btn">
          {d.payment.back}
        </Link>
      </div>
    );
  }

  const p = view.p;
  const what =
    p.kind === "crystals"
      ? `${num(p.crystals)} 💎`
      : `${d.tiers[p.tier] ?? p.tier}, ${fmt(d.shop.months, { n: p.months })}`;
  if (p.status === "pending") {
    return (
      <div className={styles.card} data-state="pending">
        <span className={styles.spinner} aria-hidden />
        <h1 role="status">{d.payment.pending}</h1>
        <p className={styles.what}>
          {what} · {num(p.amount_som)} {d.money.som}
        </p>
        <p>{d.payment.pendingBody}</p>
        {p.pay_url && (
          <a href={p.pay_url} className="btn btn-quiet">
            {d.payment.payAgain}
          </a>
        )}
      </div>
    );
  }
  if (p.status === "paid") {
    return (
      <div className={styles.card} data-state="paid">
        <p className={styles.burst} aria-hidden>
          {p.kind === "crystals" ? "💎" : p.tier === "vip" ? "★" : "✦"}
        </p>
        <h1>{d.payment.paid}</h1>
        <p className={styles.what}>
          {p.kind === "crystals"
            ? fmt(d.payment.paidCrystals, { n: num(p.crystals) })
            : fmt(d.payment.paidSub, { tier: d.tiers[p.tier] ?? p.tier, n: p.months })}
        </p>
        <Link href="/catalog" className="btn">
          {d.payment.watch}
        </Link>
      </div>
    );
  }
  const title =
    p.status === "canceled" ? d.payment.canceled : p.status === "expired" ? d.payment.expired : d.payment.failedTitle;
  return (
    <div className={styles.card} data-state="failed">
      <h1>{title}</h1>
      <p className={styles.what}>{what}</p>
      <p>{d.payment.retryBody}</p>
      <Link href="/premium" className="btn">
        {d.payment.back}
      </Link>
    </div>
  );
}
