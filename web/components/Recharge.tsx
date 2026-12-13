"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { fmt, num } from "@/lib/i18n";
import { countdown } from "@/lib/time";
import { useNow } from "@/lib/use-now";
import type { Energy, Plans, Refilled, Wallet } from "@/lib/types";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import { SponsorClip } from "./SponsorClip";
import styles from "./Recharge.module.css";

type RefillKind = "neon" | "crystal" | "crystal_full";

/**
 * Ways to get energy now: the regen timer, a sponsor clip, Neon and crystal
 * refills, and the Premium/VIP way out. `onCharged` gets the new energy.
 */
export function Recharge({ onCharged }: { onCharged?: (e: Energy) => void }) {
  const d = useDict();
  const { me, plans: loadPlans, setEnergy, setWallet } = useViewer();
  const now = useNow();
  const [plans, setPlans] = useState<Plans | null>(null);
  const [wallet, setWalletState] = useState<Wallet | null>(null);
  const [busy, setBusy] = useState<RefillKind | null>(null);
  const [note, setNote] = useState("");
  const [clip, setClip] = useState(false);
  const user = me?.user;
  const energy = me?.energy;

  useEffect(() => {
    let alive = true;
    loadPlans().then((p) => alive && setPlans(p));
    return () => {
      alive = false;
    };
  }, [loadPlans]);

  const userId = user?.id;
  useEffect(() => {
    if (!userId) return;
    let alive = true;
    api<Wallet>("/me/wallet")
      .then((w) => alive && setWalletState(w))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [userId]);

  const charged = (e: Energy, added: number) => {
    setEnergy(e);
    setNote(fmt(d.recharge.added, { n: added }));
    onCharged?.(e);
  };

  const refill = async (kind: RefillKind) => {
    setBusy(kind);
    setNote("");
    try {
      const r = await api<Refilled>("/energy/refill", { method: "POST", body: { kind } });
      setWallet(r.balances);
      setWalletState((w) =>
        w
          ? {
              ...w,
              ...r.balances,
              energy: r.energy,
              neon_refill_left: kind === "neon" ? Math.max(0, w.neon_refill_left - 1) : w.neon_refill_left,
            }
          : w,
      );
      charged(r.energy, r.added);
    } catch (e) {
      const code = e instanceof ApiFailure ? e.error.code : "";
      setNote(
        {
          energy_full: d.recharge.full,
          refill_limit: d.recharge.limit,
          not_enough_neon: d.recharge.noNeon,
          not_enough_crystals: d.recharge.noCrystals,
        }[code] ?? d.shop.failed,
      );
    } finally {
      setBusy(null);
    }
  };

  if (!energy || energy.unlimited) return null;
  const crystals = wallet?.crystals ?? me?.wallet?.crystals ?? 0;
  const neon = wallet?.neon ?? me?.wallet?.neon ?? 0;
  const p = plans;

  return (
    <div className={styles.recharge}>
      {energy.next_at && (
        <p className={styles.timer}>
          <span aria-hidden>⏳</span> {fmt(d.recharge.next, { t: countdown(energy.next_at, now) })}
        </p>
      )}
      <ul className={styles.options}>
        {p && (
          <li>
            <button type="button" className={styles.option} onClick={() => setClip(true)}>
              <span className={styles.icon} aria-hidden>
                ▶
              </span>
              <span className={styles.label}>{fmt(d.recharge.sponsor, { n: p.sponsor.reward })}</span>
            </button>
          </li>
        )}
        {user && p && (
          <>
            <li>
              <button
                type="button"
                className={styles.option}
                disabled={busy !== null || neon < p.neon_refill.price || wallet?.neon_refill_left === 0}
                onClick={() => refill("neon")}
              >
                <span className={`${styles.icon} ${styles.neon}`} aria-hidden>
                  ◆
                </span>
                <span className={styles.label}>
                  {fmt(d.recharge.neon, { n: p.neon_refill.amount, p: num(p.neon_refill.price) })}
                </span>
                {wallet && (
                  <span className={styles.sub}>
                    {wallet.neon_refill_left > 0
                      ? fmt(d.recharge.neonLeft, { n: wallet.neon_refill_left })
                      : d.recharge.limit}
                  </span>
                )}
              </button>
            </li>
            <li>
              <button
                type="button"
                className={styles.option}
                disabled={busy !== null || crystals < p.crystal_refill.price}
                onClick={() => refill("crystal")}
              >
                <span className={`${styles.icon} ${styles.crystal}`} aria-hidden>
                  💎
                </span>
                <span className={styles.label}>
                  {fmt(d.recharge.crystal, { n: p.crystal_refill.amount, p: p.crystal_refill.price })}
                </span>
              </button>
            </li>
            {energy.current < energy.max && (
              <li>
                <button
                  type="button"
                  className={styles.option}
                  disabled={busy !== null || crystals < p.crystal_refill.full_price}
                  onClick={() => refill("crystal_full")}
                >
                  <span className={`${styles.icon} ${styles.crystal}`} aria-hidden>
                    💎
                  </span>
                  <span className={styles.label}>
                    {fmt(d.recharge.crystalFull, { p: p.crystal_refill.full_price })}
                  </span>
                </button>
              </li>
            )}
          </>
        )}
      </ul>
      {user && (
        <p className={styles.balance}>
          <span>
            {d.money.neon}: <b>{num(neon)}</b>
          </span>
          <span>
            {d.money.crystals}: <b>{num(crystals)}</b>
          </span>
          <Link href="/premium#crystals" className={styles.buy}>
            {d.recharge.buyCrystals}
          </Link>
        </p>
      )}
      <p className={styles.note} role="status">
        {note}
      </p>
      {!user && (
        <div className={styles.guest}>
          <p>{d.player.rechargeGuest}</p>
          <LoginButton />
        </div>
      )}
      <Link href="/premium" className={styles.upsell}>
        <span>{d.recharge.upsell}</span>
        <span className={styles.upsellCta}>{d.recharge.upsellCta}</span>
      </Link>
      {clip && <SponsorClip onClose={() => setClip(false)} onEnergy={charged} />}
    </div>
  );
}
