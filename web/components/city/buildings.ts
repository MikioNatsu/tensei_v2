/** The doors on the City street, left to right. */
export type BuildingKey = "cinema" | "guild" | "shop" | "bank" | "quests" | "cafe" | "apartment" | "newsstand";

export type Building = {
  key: BuildingKey;
  /** Where the door leads; null: not open yet (a later phase). */
  href: string | null;
  /** Neon colour of the sign. */
  neon: string;
  /** Wall colours: base and cel shadow. */
  wall: [string, string];
  /** Height in world units (the street is 600 tall). The cinema stays low
   *  enough for its billboard to fit above the roof. */
  height: number;
};

export const BUILDINGS: Building[] = [
  { key: "cinema", href: "/catalog", neon: "#ff3d9a", wall: ["#2a1d5e", "#1b1342"], height: 310 },
  { key: "guild", href: "/studios", neon: "#2ee6ff", wall: ["#1f2a5c", "#141c40"], height: 320 },
  { key: "shop", href: "/shop", neon: "#d7ff3a", wall: ["#2d2258", "#1d163d"], height: 290 },
  { key: "bank", href: "/premium", neon: "#8fd8ff", wall: ["#1c2f55", "#12203c"], height: 420 },
  { key: "quests", href: "/quests", neon: "#ffc23d", wall: ["#33204f", "#221536"], height: 300 },
  { key: "cafe", href: "/cafe", neon: "#c79bff", wall: ["#2b1f4f", "#1c1437"], height: 270 },
  { key: "apartment", href: "/wardrobe", neon: "#45ffb0", wall: ["#24285a", "#171a3f"], height: 400 },
  { key: "newsstand", href: "/news", neon: "#ff7a3d", wall: ["#2e1f45", "#1f1530"], height: 250 },
];

/** World layout shared by the scene and the hub. */
export const WORLD = {
  height: 600,
  ground: 470, // top of the sidewalk; buildings stand on it
  feet: 506, // where walkers' feet are
  margin: 380,
  spacing: 420,
  width: 0,
};
WORLD.width = WORLD.margin * 2 + BUILDINGS.length * WORLD.spacing - (WORLD.spacing - 300);

export function buildingX(i: number): number {
  return WORLD.margin + i * WORLD.spacing;
}

export function doorX(i: number): number {
  return buildingX(i) + 150;
}

/** Tashkent hour (UTC+5, no DST) -> the street's light. */
export type DayPart = "day" | "dusk" | "night";
export function dayPart(now: Date): DayPart {
  const h = (now.getUTCHours() + 5) % 24;
  if (h >= 7 && h < 17) return "day";
  if (h >= 17 && h < 20) return "dusk";
  return "night";
}
