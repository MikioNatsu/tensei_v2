"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, ApiFailure } from "@/lib/client";
import { fmt, num } from "@/lib/i18n";
import { GUEST_LOADOUT, itemName, loadoutOf, lookOf } from "@/lib/items";
import { countdown } from "@/lib/time";
import type { Item, Look, Purchase, ShopView } from "@/lib/types";
import { useNow } from "@/lib/use-now";
import { Avatar, cropFor } from "./Avatar";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import styles from "./ItemShop.module.css";

type Mode = "buy" | "redeem";

/** The cosmetics shop: this week's rotation, the permanent basics and the shard catalog. */
export function ItemShop() {
  const d = useDict();
  const { me, setWallet, toast } = useViewer();
  const [shop, setShop] = useState<ShopView | null>(null);
  const [items, setItems] = useState<Item[] | null>(null);
  const [failed, setFailed] = useState(false);
  const signedIn = !!me?.user;

  const load = useCallback(() => {
    Promise.all([api<ShopView>("/shop"), api<{ items: Item[] }>("/items")])
      .then(([s, cat]) => {
        setShop(s);
        setItems(cat.items);
        setFailed(false);
      })
      .catch(() => setFailed(true));
  }, []);

  // Reload when the viewer is known and whenever they sign in or out.
  const viewerKey = me ? (me.user?.id ?? "guest") : null;
  useEffect(() => {
    if (viewerKey !== null) load();
  }, [viewerKey, load]);

  const owned = useMemo(() => new Set(shop?.owned ?? []), [shop]);
  const byKey = useMemo(() => new Map((items ?? []).map((it) => [it.key, it])), [items]);
  // Items are tried on over the viewer's own look (a stock look for guests).
  const base = me?.avatar ? loadoutOf(me.avatar) : GUEST_LOADOUT;

  if (!shop || !items) {
    return failed ? <p role="alert">{d.common.error}</p> : <div className={styles.skeleton} aria-hidden />;
  }

  const bought = (p: Purchase) => {
    setWallet(p.balances);
    setShop((s) => (s ? { ...s, owned: [...s.owned, p.item.key] } : s));
    toast(fmt(d.avatar.bought, { name: itemName(p.item, d.lang) }), "level");
  };

  const grid = (list: Item[], mode: Mode) => (
    <ul className={styles.grid} role="list">
      {list.map((it) => (
        <li key={it.key}>
          <Card
            item={it}
            look={lookOf({ ...base, [it.slot]: it.key }, byKey)}
            mode={mode}
            owned={owned.has(it.key)}
            shardPrice={shop.shard_price}
            onBought={bought}
          />
        </li>
      ))}
    </ul>
  );

  return (
    <div className={styles.shop}>
      {me?.wallet && (
        <p className={styles.wallet}>
          <span className={styles.neon}>
            {d.game.neon}: <b>{num(me.wallet.neon)}</b>
          </span>
          <span className={styles.crystals}>
            💎 <b>{num(me.wallet.crystals)}</b>
          </span>
          <span className={styles.shards}>
            {d.game.shards}: <b>{num(me.wallet.shards ?? 0)}</b>
          </span>
          <Link href="/wardrobe">{d.avatar.toWardrobe}</Link>
        </p>
      )}
      {!signedIn && me && (
        <section className={`panel ${styles.gate}`}>
          <p>{d.avatar.login}</p>
          <LoginButton />
        </section>
      )}

      <section aria-labelledby="rotation-title" className={styles.section}>
        <header className={styles.head}>
          <h2 id="rotation-title">{d.avatar.rotation}</h2>
          <RotationTimer endsAt={shop.ends_at} />
        </header>
        {grid(shop.rotation, "buy")}
      </section>

      <section aria-labelledby="permanent-title" className={styles.section}>
        <header className={styles.head}>
          <h2 id="permanent-title">{d.avatar.permanent}</h2>
        </header>
        {grid(shop.permanent, "buy")}
      </section>

      {shop.shards.length > 0 && (
        <section aria-labelledby="shards-title" className={styles.section}>
          <header className={styles.head}>
            <h2 id="shards-title">{d.avatar.shardCatalog}</h2>
            <span className={styles.timer}>{fmt(d.avatar.shardLead, { n: shop.shard_price })}</span>
          </header>
          {grid(shop.shards, "redeem")}
        </section>
      )}
    </div>
  );
}

/** Time left in this week's rotation (rendered after the shop loads, so on the client). */
function RotationTimer({ endsAt }: { endsAt: string }) {
  const d = useDict();
  const now = useNow(60_000);
  return <span className={styles.timer}>{fmt(d.avatar.rotationEnds, { t: countdown(endsAt, now) })}</span>;
}

const CONFIRM_MS = 4000;

/** One item: a try-on preview over the viewer's own look and a two-step buy button. */
function Card({
  item,
  look,
  mode,
  owned,
  shardPrice,
  onBought,
}: {
  item: Item;
  look: Look;
  mode: Mode;
  owned: boolean;
  shardPrice: number;
  onBought: (p: Purchase) => void;
}) {
  const d = useDict();
  const { me } = useViewer();
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => () => void (timer.current && clearTimeout(timer.current)), []);

  const name = itemName(item, d.lang);
  const zoom = cropFor(item.slot);

  const price =
    mode === "redeem"
      ? fmt(d.game.shardsN, { n: shardPrice })
      : item.price?.neon
        ? `${num(item.price.neon)} ${d.game.neon}`
        : `${num(item.price?.crystals ?? 0)} 💎`;
  const btnClass = mode === "redeem" ? "btn btn-crystal" : item.price?.neon ? "btn btn-neon" : "btn btn-crystal";

  const act = async () => {
    if (!confirm) {
      setConfirm(true);
      setError(null);
      timer.current = setTimeout(() => setConfirm(false), CONFIRM_MS);
      return;
    }
    if (timer.current) clearTimeout(timer.current);
    setConfirm(false);
    setBusy(true);
    try {
      onBought(
        await api<Purchase>(mode === "redeem" ? "/shop/redeem" : "/shop/buy", {
          method: "POST",
          body: { key: item.key },
        }),
      );
    } catch (e) {
      const code = e instanceof ApiFailure ? e.error.code : "";
      setError(code.startsWith("not_enough") ? code : "failed");
    } finally {
      setBusy(false);
    }
  };

  return (
    <article className={styles.card} data-rarity={item.rarity}>
      <div className={styles.preview}>
        <Avatar look={look} label={fmt(d.avatar.preview, { name })} />
        {zoom !== "full" && (
          <span className={styles.zoom} aria-hidden>
            <Avatar look={look} crop={zoom} />
          </span>
        )}
      </div>
      <div className={styles.body}>
        <span className={styles.rarity}>
          {d.avatar.rarity[item.rarity]} · {d.avatar.slots[item.slot]}
        </span>
        <h3 className={styles.name}>{name}</h3>
        {owned ? (
          <p className={styles.owned}>
            ✓ {d.avatar.owned} · <Link href={`/wardrobe?slot=${item.slot}`}>{d.avatar.wear}</Link>
          </p>
        ) : me?.user ? (
          <button type="button" className={btnClass} onClick={act} disabled={busy} aria-live="polite">
            {confirm
              ? fmt(d.avatar.confirm, { p: price })
              : mode === "redeem"
                ? fmt(d.avatar.redeem, { n: shardPrice })
                : price}
          </button>
        ) : (
          <p className={styles.price}>{price}</p>
        )}
        {error && (
          <p className={styles.error} role="alert">
            {error === "failed" ? d.avatar.failed : d.avatar.notEnough}{" "}
            {error === "not_enough_neon" && <Link href="/quests">{d.avatar.earnNeon}</Link>}
            {error === "not_enough_crystals" && <Link href="/premium#crystals">{d.avatar.getCrystals}</Link>}
          </p>
        )}
      </div>
    </article>
  );
}
