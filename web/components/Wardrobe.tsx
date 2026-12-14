"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/client";
import { fmt } from "@/lib/i18n";
import { itemName, lookOf, RARITY_ORDER, REQUIRED, SLOTS } from "@/lib/items";
import type { AvatarState, Item, Loadout, Rewards, Slot } from "@/lib/types";
import { Avatar, cropFor } from "./Avatar";
import { LoginButton } from "./Hud";
import { useDict, useViewer } from "./providers";
import styles from "./Wardrobe.module.css";

/** The dressing room: the avatar on a stage, slot tabs and try-on tiles. */
export function Wardrobe() {
  const d = useDict();
  const { me, celebrate, refresh, toast } = useViewer();
  const signedIn = !!me?.user;
  const [items, setItems] = useState<Item[] | null>(null);
  const [state, setState] = useState<AvatarState | null>(null);
  const [draft, setDraft] = useState<Loadout>({});
  const [slot, setSlot] = useState<Slot>(() => {
    if (typeof window === "undefined") return "hair";
    const s = new URLSearchParams(window.location.search).get("slot") as Slot | null;
    return s && SLOTS.includes(s) ? s : "hair";
  });
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (!signedIn) return;
    Promise.all([api<{ items: Item[] }>("/items"), api<AvatarState>("/me/avatar")])
      .then(([cat, st]) => {
        setItems(cat.items);
        setState(st);
        setDraft(st.loadout);
      })
      .catch(() => setFailed(true));
  }, [signedIn]);

  const byKey = useMemo(() => new Map((items ?? []).map((it) => [it.key, it])), [items]);

  if (!me) return <div className={styles.skeleton} aria-hidden />;
  if (!signedIn) {
    return (
      <section className={`panel ${styles.gate}`}>
        <p>{d.avatar.login}</p>
        <LoginButton />
      </section>
    );
  }
  if (!items || !state) {
    return failed ? <p role="alert">{d.common.error}</p> : <div className={styles.skeleton} aria-hidden />;
  }

  const owned = new Set(state.owned);
  const wearable = (it: Item) => it.source === "default" || owned.has(it.key) || (it.source === "vip" && state.vip);
  const locked = SLOTS.map((s) => draft[s])
    .map((k) => (k ? byKey.get(k) : undefined))
    .filter((it): it is Item => !!it && !wearable(it));
  const dirty = SLOTS.some((s) => (draft[s] ?? "") !== (state.loadout[s] ?? ""));

  const lockText = (it: Item) => {
    switch (it.source) {
      case "level":
        return fmt(d.avatar.lock.level, { n: it.level_req ?? 0 });
      case "vip":
        return d.avatar.lock.vip;
      case "founder":
        return d.avatar.lock.founder;
      case "quest":
        return d.avatar.lock.quest;
    }
    return d.avatar.lock.shop;
  };

  const tiles = items
    .filter((it) => it.slot === slot)
    .sort((a, b) => Number(wearable(b)) - Number(wearable(a)) || RARITY_ORDER[a.rarity] - RARITY_ORDER[b.rarity]);
  const optional = !REQUIRED.includes(slot);

  const save = async () => {
    setBusy(true);
    try {
      const changes: Loadout = {};
      for (const s of SLOTS) changes[s] = draft[s] ?? "";
      for (const s of REQUIRED) if (!changes[s]) delete changes[s];
      const out = await api<{ state: AvatarState; rewards?: Rewards }>("/me/avatar", {
        method: "PUT",
        body: { loadout: changes },
      });
      setState(out.state);
      setDraft(out.state.loadout);
      toast(d.avatar.saved, "level");
      if (out.rewards) celebrate(out.rewards);
      else void refresh();
    } catch {
      toast(d.avatar.failed, "info");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={styles.room}>
      <section className={styles.stage} aria-label={d.avatar.you}>
        <div className={styles.figure}>
          <Avatar look={lookOf(draft, byKey)} label={d.avatar.you} />
        </div>
        <div className={styles.actions}>
          {locked.length > 0 ? (
            <p className={styles.note}>
              {locked.map((it) => itemName(it, d.lang)).join(", ")}: {lockText(locked[0])}.{" "}
              {locked[0].source === "shop" && <Link href="/shop">{d.avatar.toShop}</Link>}
            </p>
          ) : (
            dirty && <p className={styles.note}>{d.avatar.unsaved}</p>
          )}
          <div className={styles.buttons}>
            <button type="button" className="btn" onClick={save} disabled={busy || !dirty || locked.length > 0}>
              {busy ? d.avatar.saving : d.avatar.save}
            </button>
            <button
              type="button"
              className="btn btn-quiet"
              onClick={() => setDraft(state.loadout)}
              disabled={busy || !dirty}
            >
              {d.avatar.reset}
            </button>
          </div>
        </div>
      </section>

      <section className={styles.picker} aria-labelledby="slot-title">
        <div className={styles.tabs} role="tablist" aria-label={d.avatar.wardrobe}>
          {SLOTS.map((s) => (
            <button
              key={s}
              type="button"
              role="tab"
              aria-selected={s === slot}
              className={styles.tab}
              onClick={() => setSlot(s)}
            >
              {d.avatar.slots[s]}
            </button>
          ))}
        </div>
        <h2 id="slot-title" className={styles.slotTitle}>
          {d.avatar.slots[slot]}
        </h2>
        {(slot === "top" || slot === "bottom") && draft.outfit && <p className={styles.hint}>{d.avatar.outfitHides}</p>}
        <ul className={styles.grid} role="list">
          {optional && (
            <li>
              <button
                type="button"
                className={styles.tile}
                aria-pressed={!draft[slot]}
                onClick={() => setDraft({ ...draft, [slot]: "" })}
              >
                <span className={`${styles.preview} ${styles.empty}`} aria-hidden>
                  <Avatar look={lookOf({ ...draft, [slot]: "" }, byKey)} crop={cropFor(slot)} />
                </span>
                <span className={styles.name}>{d.avatar.none}</span>
              </button>
            </li>
          )}
          {tiles.map((it) => {
            const can = wearable(it);
            return (
              <li key={it.key}>
                <button
                  type="button"
                  className={styles.tile}
                  data-rarity={it.rarity}
                  data-locked={!can || undefined}
                  aria-pressed={draft[slot] === it.key}
                  onClick={() => setDraft({ ...draft, [slot]: it.key })}
                >
                  <span className={styles.preview} aria-hidden>
                    <Avatar look={lookOf({ ...draft, [slot]: it.key }, byKey)} crop={cropFor(slot)} />
                  </span>
                  <span className={styles.name}>{itemName(it, d.lang)}</span>
                  <span className={styles.meta}>{can ? d.avatar.rarity[it.rarity] : `🔒 ${lockText(it)}`}</span>
                </button>
              </li>
            );
          })}
        </ul>
      </section>
    </div>
  );
}
