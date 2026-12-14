import type { Item, Lang, Look, Loadout, Slot } from "./types";

export const SLOTS: Slot[] = ["body", "skin", "hair", "eyes", "top", "bottom", "outfit", "shoes", "accessory", "aura"];

/** The stock look shown to guests (all default items). */
export const GUEST_LOADOUT: Loadout = {
  body: "body_a",
  skin: "skin_2",
  hair: "hair_short_ink",
  eyes: "eyes_round_cyan",
  top: "top_tee_white",
  bottom: "bottom_pants_navy",
  shoes: "shoes_kicks_white",
};

/** Slots that always hold something. */
export const REQUIRED: Slot[] = ["body", "skin", "eyes"];

export const RARITY_ORDER = { common: 0, rare: 1, epic: 2, legendary: 3 } as const;

export function itemName(it: Item, lang: Lang): string {
  return lang === "ru" ? it.name_ru : it.name_uz;
}

/** Draws a loadout with the catalog's art. */
export function lookOf(loadout: Loadout, byKey: Map<string, Item>): Look {
  const out: Look = {};
  for (const [slot, key] of Object.entries(loadout)) {
    const it = key ? byKey.get(key) : undefined;
    if (it) out[slot] = { key: it.key, assets: it.assets };
  }
  return out;
}

/** The loadout behind a resolved look. */
export function loadoutOf(look: Look | undefined): Loadout {
  const out: Loadout = {};
  for (const [slot, part] of Object.entries(look ?? {})) if (part) out[slot as Slot] = part.key;
  return out;
}
