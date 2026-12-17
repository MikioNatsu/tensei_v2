"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { Suspense, useCallback, useRef, useState, useSyncExternalStore } from "react";
import { fmt, num } from "@/lib/i18n";
import { Avatar } from "./Avatar";
import { EnergyGauge } from "./EnergyGauge";
import { useDict, useViewer } from "./providers";
import { Recharge } from "./Recharge";
import { TelegramLogin } from "./TelegramLogin";
import styles from "./Hud.module.css";

/** The game HUD on top of every page: navigation, energy, the player. */
export function Hud() {
  const d = useDict();
  const { me } = useViewer();

  return (
    <header className={styles.hud}>
      <div className={styles.inner}>
        <Link href="/" className={styles.logo} aria-label="Tensei">
          TENSEI
        </Link>
        <nav className={styles.nav} aria-label={d.nav.home}>
          <Link href="/city" className={styles.navCity}>
            {d.nav.city}
          </Link>
          <Link href="/catalog">{d.nav.catalog}</Link>
          <Link href="/quests">{d.nav.quests}</Link>
          <Link href="/schedule">{d.nav.schedule}</Link>
          <Link href="/news">{d.nav.news}</Link>
          <Link href="/shop">{d.nav.shop}</Link>
          <Link href="/premium" className={styles.navPremium}>
            {d.nav.premium}
          </Link>
          {me?.user && me.user.role !== "user" && (
            <Link href="/admin" className={styles.navAdmin}>
              {d.nav.admin}
            </Link>
          )}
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
          {me?.wallet && (
            <Link href="/quests" className={styles.neon} aria-label={`${d.game.neon}: ${me.wallet.neon}`}>
              <span aria-hidden className={styles.neonMark} />
              {num(me.wallet.neon)}
            </Link>
          )}
          {me?.game && <QuestBell ready={me.game.quests_ready + (me.game.streak_ready ? 1 : 0)} />}
          {me?.user ? (
            <span className={styles.player}>
              <Link
                href="/profile"
                className={styles.ring}
                style={
                  {
                    "--xp": `${me.game ? Math.round((me.game.xp_into / me.game.xp_next) * 100) : 0}%`,
                  } as React.CSSProperties
                }
                aria-label={`${d.game.profile}: ${fmt(d.auth.level, { n: me.game?.level ?? me.user.level })}`}
              >
                {me.avatar?.body ? (
                  <span className={`${styles.avatar} ${styles.bust}`} aria-hidden>
                    <Avatar look={me.avatar} crop="bust" />
                  </span>
                ) : me.user.photo_url ? (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img src={me.user.photo_url} alt="" width={36} height={36} className={styles.avatar} />
                ) : (
                  <span className={styles.avatar} aria-hidden>
                    {me.user.first_name.slice(0, 1)}
                  </span>
                )}
                {me.game && (
                  <span className={styles.rank} data-rank={me.game.rank} aria-hidden>
                    {me.game.rank}
                  </span>
                )}
              </Link>
              <span className={styles.who}>
                <span className={styles.name}>{me.user.first_name}</span>
                <span className={styles.level}>
                  {fmt(d.auth.level, { n: me.game?.level ?? me.user.level })}
                  {me.tier !== "free" && (
                    <span className={`${styles.badge} ${styles[me.tier]}`}>{d.tiers[me.tier]}</span>
                  )}
                </span>
              </span>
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

/** Link to the quests page; the badge counts rewards waiting to be claimed. */
function QuestBell({ ready }: { ready: number }) {
  const d = useDict();
  return (
    <Link
      href="/quests"
      className={styles.bell}
      aria-label={ready > 0 ? fmt(d.game.questsReady, { n: ready }) : d.game.quests}
    >
      <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden>
        <path
          d="M12 3a6 6 0 0 0-6 6v3.5L4 16v1h16v-1l-2-3.5V9a6 6 0 0 0-6-6Zm-2.5 15a2.5 2.5 0 0 0 5 0"
          fill="none"
          stroke="currentColor"
          strokeWidth="2.2"
          strokeLinejoin="round"
        />
      </svg>
      {ready > 0 && <span className={styles.bellCount}>{ready}</span>}
    </Link>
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
