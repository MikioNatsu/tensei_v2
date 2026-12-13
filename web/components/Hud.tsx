"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { Suspense, useCallback, useRef, useState, useSyncExternalStore } from "react";
import { fmt, num } from "@/lib/i18n";
import { EnergyGauge } from "./EnergyGauge";
import { useDict, useViewer } from "./providers";
import { Recharge } from "./Recharge";
import { TelegramLogin } from "./TelegramLogin";
import styles from "./Hud.module.css";

/** The game HUD on top of every page: navigation, energy, the player. */
export function Hud() {
  const d = useDict();
  const { me, logout } = useViewer();

  return (
    <header className={styles.hud}>
      <div className={styles.inner}>
        <Link href="/" className={styles.logo} aria-label="Tensei">
          TENSEI
        </Link>
        <nav className={styles.nav} aria-label={d.nav.home}>
          <Link href="/">{d.nav.home}</Link>
          <Link href="/catalog">{d.nav.catalog}</Link>
          <Link href="/premium" className={styles.navPremium}>
            {d.nav.premium}
          </Link>
        </nav>
        <div className={styles.status}>
          {me?.energy && <EnergyButton />}
          {me?.wallet && (
            <Link
              href="/premium#crystals"
              className={styles.crystals}
              aria-label={`${d.money.crystals}: ${me.wallet.crystals}`}
            >
              <span aria-hidden>💎</span> {num(me.wallet.crystals)}
            </Link>
          )}
          {me?.user ? (
            <span className={styles.player}>
              {me.user.photo_url ? (
                // eslint-disable-next-line @next/next/no-img-element
                <img src={me.user.photo_url} alt="" width={36} height={36} className={styles.avatar} />
              ) : (
                <span className={styles.avatar} aria-hidden>
                  {me.user.first_name.slice(0, 1)}
                </span>
              )}
              <span className={styles.who}>
                <span className={styles.name}>{me.user.first_name}</span>
                <span className={styles.level}>
                  {fmt(d.auth.level, { n: me.user.level })}
                  {me.tier !== "free" && (
                    <span className={`${styles.badge} ${styles[me.tier]}`}>{d.tiers[me.tier]}</span>
                  )}
                </span>
              </span>
              <button type="button" className={styles.link} onClick={logout}>
                {d.auth.logout}
              </button>
            </span>
          ) : (
            me && <LoginButton compact />
          )}
          <Suspense fallback={null}>
            <LangSwitch />
          </Suspense>
        </div>
      </div>
    </header>
  );
}

/** The HUD gauge; for free viewers it opens the recharge screen. */
function EnergyButton() {
  const d = useDict();
  const { me } = useViewer();
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  if (!me?.energy) return null;
  if (me.energy.unlimited) return <EnergyGauge energy={me.energy} />;
  return (
    <>
      <button
        type="button"
        className={styles.energy}
        aria-haspopup="dialog"
        title={d.recharge.title}
        onClick={() => {
          setOpen(true);
          dialog.current?.showModal();
        }}
      >
        <EnergyGauge energy={me.energy} />
      </button>
      <dialog
        ref={dialog}
        className={`panel ${styles.dialog} ${styles.rechargeDialog}`}
        onClose={() => setOpen(false)}
        aria-labelledby="hud-recharge"
      >
        <h2 id="hud-recharge">{d.recharge.title}</h2>
        {open && <Recharge />}
        <button type="button" className="btn btn-quiet" onClick={() => dialog.current?.close()}>
          {d.player.close}
        </button>
      </dialog>
    </>
  );
}

const noSubscribe = () => () => {};

/** Link to this page on the other language's host (ru.<host> or <host>). */
function LangSwitch() {
  const d = useDict();
  const pathname = usePathname();
  const host = useSyncExternalStore(
    noSubscribe,
    () => window.location.host,
    () => "",
  );
  if (!host) return null;
  const other = host.startsWith("ru.") ? host.slice(3) : "ru." + host;
  return (
    <a href={`//${other}${pathname}`} className={styles.link} hrefLang={d.lang === "uz" ? "ru" : "uz"}>
      {d.nav.switchLang}
    </a>
  );
}

export function LoginButton({ compact = false }: { compact?: boolean }) {
  const d = useDict();
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const close = useCallback(() => {
    dialog.current?.close();
    setOpen(false);
  }, []);
  return (
    <>
      <button
        type="button"
        className={compact ? `btn ${styles.compact}` : "btn"}
        onClick={() => {
          setOpen(true);
          dialog.current?.showModal();
        }}
      >
        {compact ? (
          <>
            <span className={styles.long}>{d.auth.login}</span>
            <span className={styles.short}>{d.auth.loginShort}</span>
          </>
        ) : (
          d.auth.login
        )}
      </button>
      <dialog
        ref={dialog}
        className={`panel ${styles.dialog}`}
        onClose={() => setOpen(false)}
        aria-labelledby="login-title"
      >
        <h2 id="login-title">{d.auth.loginTitle}</h2>
        <p>{d.auth.loginBody}</p>
        {open && <TelegramLogin onDone={close} />}
        <button type="button" className="btn btn-quiet" onClick={close}>
          {d.player.close}
        </button>
      </dialog>
    </>
  );
}
