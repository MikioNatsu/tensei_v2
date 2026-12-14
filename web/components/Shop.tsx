"use client";

import { useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { fmt, num, som } from "@/lib/i18n";
import { dateTime } from "@/lib/time";
import type { Applied, Payment, Plans, SubPlan } from "@/lib/types";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import styles from "./Shop.module.css";

type PaidTier = "premium" | "vip";

/** Tier cards with a period picker, then crystal packs. */
export function Shop({ plans }: { plans: Plans }) {
  const d = useDict();
  const { me, refresh, setWallet } = useViewer();
  const months = [...new Set(plans.subscriptions.map((p) => p.months))].sort((a, b) => a - b);
  const [period, setPeriod] = useState(months[0] ?? 1);
  const [busy, setBusy] = useState("");
  const [confirm, setConfirm] = useState<PaidTier | null>(null);
  const [message, setMessage] = useState<{ text: string; ok: boolean } | null>(null);
  const user = me?.user;
  const sub = me?.subscription;
  const crystals = me?.wallet?.crystals ?? 0;

  const plan = (tier: PaidTier, m = period) => plans.subscriptions.find((p) => p.tier === tier && p.months === m);
  const discount = (p: SubPlan) => {
    const base = plan(p.tier, 1);
    return base ? Math.round((1 - p.som / (base.som * p.months)) * 100) : 0;
  };
  const base = plans.crystal_packs[0];
  const packBonus = (c: number, s: number) => (base ? Math.round(((c * base.som) / base.crystals / s - 1) * 100) : 0);

  const fail = (e: unknown) => {
    if (e instanceof ApiFailure && e.error.code === "not_enough_crystals") {
      const det = e.error.details as { need: number; have: number };
      setMessage({ text: fmt(d.shop.notEnough, { need: num(det.need), have: num(det.have) }), ok: false });
    } else if (e instanceof ApiFailure && e.error.code === "payments_unavailable") {
      setMessage({ text: d.shop.unavailable, ok: false });
    } else {
      setMessage({ text: d.shop.failed, ok: false });
    }
  };

  /** InPay: create the order, then leave for the payment page. */
  const checkout = async (key: string, path: string, body: Record<string, unknown>) => {
    setBusy(key);
    setMessage(null);
    try {
      const res = await api<Payment | { payment: Payment }>(path, {
        method: "POST",
        body: { ...body, return_to: window.location.origin },
      });
      const p = "payment" in res ? res.payment : res;
      if (p.pay_url) window.location.assign(p.pay_url);
    } catch (e) {
      fail(e);
      setBusy("");
    }
  };

  const payWithCrystals = async (tier: PaidTier) => {
    setBusy(tier + ":crystal");
    setMessage(null);
    try {
      const res = await api<{ applied: Applied; balances: { neon: number; crystals: number } }>("/subscribe", {
        method: "POST",
        body: { tier, months: period, pay: "crystal" },
      });
      setWallet(res.balances);
      await refresh();
      setMessage({ text: fmt(d.shop.done, { tier: d.tiers[res.applied.status.tier] }), ok: true });
    } catch (e) {
      fail(e);
    } finally {
      setBusy("");
      setConfirm(null);
    }
  };

  const perks = (tier: "free" | PaidTier) =>
    d.shop.perks[tier].map((p) =>
      fmt(p, {
        max: plans.max_energy,
        cost: plans.episode_cost,
        h: plans.early_hours,
        c: tier === "vip" ? plans.vip_monthly_crystals : plans.early_unlock_crystals,
      }),
    );

  const current = (tier: "free" | PaidTier) => {
    if ((sub?.tier ?? "free") !== tier || !me) return null;
    return (
      <p className={styles.current}>
        {d.shop.current}
        {sub?.until && ` · ${fmt(d.shop.until, { t: dateTime(sub.until, d.locale) })}`}
      </p>
    );
  };

  return (
    <>
      <section aria-labelledby="tiers-title" className={styles.tiers}>
        <h2 id="tiers-title" className="sr-only">
          {d.shop.title}
        </h2>
        <div className={styles.periods} role="radiogroup" aria-label={d.shop.period}>
          {months.map((m) => {
            const vip = plan("vip", m);
            const off = vip ? discount(vip) : 0;
            return (
              <button
                key={m}
                type="button"
                role="radio"
                aria-checked={period === m}
                className={styles.period}
                onClick={() => {
                  setPeriod(m);
                  setConfirm(null);
                }}
              >
                {fmt(d.shop.months, { n: m })}
                {off > 0 && <span className={styles.save}>{fmt(d.shop.save, { p: off })}</span>}
              </button>
            );
          })}
        </div>

        <div className={styles.cards}>
          <article className={`${styles.card} ${styles.free}`}>
            <h3 className={styles.tier}>{d.tiers.free}</h3>
            {current("free")}
            <p className={styles.price}>0</p>
            <ul className={styles.perks}>
              {perks("free").map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          </article>

          {(["premium", "vip"] as const).map((tier) => {
            const p = plan(tier);
            if (!p) return null;
            const off = discount(p);
            const queued = tier === "premium" && sub?.tier === "vip" && sub.premium_until;
            return (
              <article key={tier} className={`${styles.card} ${styles[tier]}`}>
                <h3 className={styles.tier}>{d.tiers[tier]}</h3>
                {current(tier)}
                {queued && (
                  <p className={styles.current}>{fmt(d.shop.queued, { t: dateTime(sub.vip_until!, d.locale) })}</p>
                )}
                <p className={styles.price}>
                  {num(p.som)} <span className={styles.unit}>{d.money.som}</span>
                </p>
                <p className={styles.per}>
                  {p.months > 1 && fmt(d.shop.perMonth, { p: som(Math.round(p.som / p.months), d) })}
                  {off > 0 && <span className={styles.save}>{fmt(d.shop.save, { p: off })}</span>}
                </p>
                <ul className={styles.perks}>
                  {perks(tier).map((x) => (
                    <li key={x}>{x}</li>
                  ))}
                </ul>
                <div className={styles.buy}>
                  {!user ? (
                    me && <LoginButton />
                  ) : (
                    <>
                      {plans.payments_enabled && (
                        <button
                          type="button"
                          className={tier === "vip" ? "btn btn-vip" : "btn"}
                          disabled={busy !== ""}
                          onClick={() => checkout(tier, "/subscribe", { tier, months: period, pay: "inpay" })}
                        >
                          {fmt(d.shop.payInpay, { p: som(p.som, d) })}
                        </button>
                      )}
                      {p.crystals > 0 &&
                        (confirm === tier ? (
                          <button
                            type="button"
                            className="btn btn-crystal"
                            disabled={busy !== ""}
                            onClick={() => payWithCrystals(tier)}
                            aria-describedby={`balance-${tier}`}
                          >
                            {d.player.confirm}: {num(p.crystals)} 💎
                          </button>
                        ) : (
                          <button
                            type="button"
                            className="btn btn-quiet"
                            disabled={busy !== ""}
                            onClick={() => setConfirm(tier)}
                          >
                            {fmt(d.shop.payCrystals, { c: num(p.crystals) })}
                          </button>
                        ))}
                      {confirm === tier && (
                        <p id={`balance-${tier}`} className={styles.balance}>
                          {fmt(d.shop.balance, { n: num(crystals) })}
                        </p>
                      )}
                    </>
                  )}
                </div>
              </article>
            );
          })}
        </div>

        <p className={styles.message} role="status" data-ok={message?.ok ?? undefined}>
          {message?.text}
        </p>
        {!plans.payments_enabled && <p className={styles.note}>{d.shop.unavailable}</p>}
        {plans.payments_enabled && <p className={styles.note}>{d.shop.methods}</p>}
        <p className={styles.note}>
          {d.shop.upgradeNote} {d.shop.queueNote}
        </p>
      </section>

      <section id="crystals" aria-labelledby="crystals-title" className={styles.crystals}>
        <div className={styles.crystalsHead}>
          <h2 id="crystals-title">{d.shop.crystalsTitle}</h2>
          <p>{d.shop.crystalsLead}</p>
          {user && <p className={styles.balance}>{fmt(d.shop.balance, { n: num(crystals) })}</p>}
        </div>
        <ul className={styles.packs}>
          {plans.crystal_packs.map((pk, i) => {
            const bonus = packBonus(pk.crystals, pk.som);
            return (
              <li key={pk.key} className={styles.pack} style={{ "--gems": Math.min(i + 1, 4) } as React.CSSProperties}>
                <span className={styles.gem} aria-hidden>
                  💎
                </span>
                <span className={styles.amount}>{num(pk.crystals)}</span>
                {bonus > 0 && <span className={styles.bonus}>{fmt(d.shop.bonus, { p: bonus })}</span>}
                {user && plans.payments_enabled ? (
                  <button
                    type="button"
                    className="btn btn-crystal"
                    disabled={busy !== ""}
                    onClick={() => checkout(pk.key, "/crystals/checkout", { pack: pk.key })}
                  >
                    {som(pk.som, d)}
                  </button>
                ) : (
                  <span className={styles.packPrice}>{som(pk.som, d)}</span>
                )}
              </li>
            );
          })}
        </ul>
        {me && !user && (
          <div className={styles.login}>
            <p>{d.shop.loginToBuy}</p>
            <LoginButton />
          </div>
        )}
      </section>
    </>
  );
}
