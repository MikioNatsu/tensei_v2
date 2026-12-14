import { useId } from "react";
import type { ItemAssets, Look } from "@/lib/types";
import styles from "./Avatar.module.css";

// The placeholder avatar: a cel-shaded vector figure assembled from the
// worn items' `assets` ({shape, main, shade, trim}). When the art pipeline
// delivers layer images (docs/ART.md), an item's assets carry `src` and that
// layer is drawn as an image instead. One coordinate space for every layer:
// 120 x 250, the figure centred on x = 60.

const INK = "#140f2e";
const W = 120;
const H = 250;

type Paint = "main" | "shade" | "trim" | "skin" | "skinShade" | (string & {});
type Shape = {
  d: string;
  fill?: Paint;
  /** Mirror around the centre line too (the right half of a symmetric part). */
  mirror?: boolean;
  /** No cel shadow (small details, glass, glows). */
  flat?: boolean;
  /** Stroke-only line in this paint. */
  line?: Paint;
  width?: number;
  opacity?: number;
};

type Build = { L: number; R: number; WL: number; WR: number; HL: number; HR: number };
const BUILDS: Record<string, Build> = {
  a: { L: 40, R: 80, WL: 43, WR: 77, HL: 41, HR: 79 },
  b: { L: 35, R: 85, WL: 39, WR: 81, HL: 38, HR: 82 },
};

type Palette = { main: string; shade: string; trim: string; skin: string; skinShade: string };

function paint(p: Paint | undefined, pal: Palette, shaded: boolean): string {
  switch (p ?? "main") {
    case "main":
      return shaded ? pal.shade : pal.main;
    case "shade":
      return shaded ? `color-mix(in oklab, ${pal.shade} 78%, ${INK})` : pal.shade;
    case "trim":
      return shaded ? `color-mix(in oklab, ${pal.trim} 72%, ${INK})` : pal.trim;
    case "skin":
      return shaded ? pal.skinShade : pal.skin;
    case "skinShade":
      return pal.skinShade;
    default:
      return shaded ? `color-mix(in oklab, ${p} 75%, ${INK})` : (p as string);
  }
}

const MIRROR = `matrix(-1 0 0 1 ${W} 0)`;

/** Draws shapes in order; each gets its fill, its cel shadow (the part of it
 *  right of a diagonal light line) and its ink outline before the next. */
function Cel({ shapes, pal, clip }: { shapes: Shape[]; pal: Palette; clip: string }) {
  const out: React.ReactNode[] = [];
  shapes.forEach((s, i) => {
    const copies = s.mirror ? [undefined, MIRROR] : [undefined];
    copies.forEach((transform, j) => {
      const k = `${i}-${j}`;
      if (s.line) {
        out.push(
          <path
            key={k}
            d={s.d}
            transform={transform}
            fill="none"
            stroke={paint(s.line, pal, false)}
            strokeWidth={s.width ?? 1.2}
            strokeLinecap="round"
            opacity={s.opacity}
          />,
        );
        return;
      }
      out.push(
        <path
          key={k + "f"}
          d={s.d}
          transform={transform}
          style={{ fill: paint(s.fill, pal, false) }}
          opacity={s.opacity}
        />,
      );
      if (!s.flat) {
        out.push(
          <g key={k + "s"} clipPath={`url(#${clip})`}>
            <path d={s.d} transform={transform} style={{ fill: paint(s.fill, pal, true) }} opacity={s.opacity} />
          </g>,
        );
      }
      out.push(
        <path
          key={k + "o"}
          d={s.d}
          transform={transform}
          fill="none"
          stroke={INK}
          strokeWidth={s.width ?? 1.5}
          strokeLinejoin="round"
        />,
      );
    });
  });
  return <>{out}</>;
}

// ---- body ----

function bodyShapes(b: Build): Shape[] {
  const { L, R, WL, WR, HL, HR } = b;
  return [
    { d: `M${HL + 1} 142 L59 142 L58 230 L${HL + 6} 230 Z`, fill: "skin", mirror: true },
    {
      d: `M${HL + 5} 227 L58 227 L58.5 235 C58.5 237 57 237.5 55 237.5 L${HL + 2} 237.5 C${HL} 237.5 ${HL} 233 ${HL + 5} 227 Z`,
      fill: "skin",
      mirror: true,
    },
    {
      d: `M${L + 1} 82 C${L - 5} 84 ${L - 7} 90 ${L - 8} 100 L${L - 12} 142 C${L - 12} 148 ${L - 4} 149 ${L - 4} 143 L${L + 1} 104 Z`,
      fill: "skin",
      mirror: true,
    },
    {
      d: `M${L} 82 C${L + 6} 76 ${R - 6} 76 ${R} 82 L${WR} 124 C${WR - 1} 132 ${HR - 1} 138 ${HR} 144 L${HL} 144 C${HL + 1} 138 ${WL + 1} 132 ${WL} 124 Z`,
      fill: "skin",
    },
    { d: "M54 62 L66 62 L67 80 L53 80 Z", fill: "skin" },
    { d: "M41 42 C35.5 40 35 51 41.5 52 Z", fill: "skin", mirror: true },
    {
      d: "M40 42 C40 22 49 16 60 16 C71 16 80 22 80 42 C80 55 75 63 67 68 C63 71 57 71 53 68 C45 63 40 55 40 42 Z",
      fill: "skin",
    },
  ];
}

// ---- clothes, per build ----

function torsoCover(b: Build, bottom: number): string {
  const { L, R, WL, WR, HL, HR } = b;
  const hemL = bottom > 136 ? HL - 1 : WL - 1;
  const hemR = bottom > 136 ? HR + 1 : WR + 1;
  return `M${L - 1} 81 C${L + 4} 77 50 77 52 77 C55 83 65 83 68 77 C70 77 ${R - 4} 77 ${R + 1} 81 L${WR + 1} 124 C${WR} 130 ${hemR} ${bottom - 6} ${hemR} ${bottom} L${hemL} ${bottom} C${hemL} ${bottom - 6} ${WL} 130 ${WL - 1} 124 Z`;
}

function longSleeve(b: Build, cuff = true): Shape[] {
  const { L } = b;
  const out: Shape[] = [
    { d: `M${L} 81 C${L - 6} 83 ${L - 8} 90 ${L - 9} 100 L${L - 13} 138 L${L - 3} 140 L${L + 2} 104 Z`, mirror: true },
  ];
  if (cuff)
    out.push({
      d: `M${L - 12.6} 133 L${L - 2.6} 135 L${L - 3} 140 L${L - 13} 138 Z`,
      fill: "trim",
      mirror: true,
      flat: true,
    });
  return out;
}

function pants(b: Build, hem: number): Shape[] {
  const { HL, WL } = b;
  const inner = hem > 200 ? 58.6 : 59.2;
  const outer = HL + (hem > 200 ? 4.6 : 1.5);
  return [
    { d: `M${WL - 1} 130 L60 130 L60 146 L${inner} ${hem} L${outer} ${hem} L${HL - 1} 142 Z`, mirror: true },
    { d: `M${WL - 1} 130 L60 130 L60 136 L${WL - 1.2} 136 Z`, fill: "shade", mirror: true, flat: true },
  ];
}

function jacketPanels(b: Build, bottom: number, inner: Paint): Shape[] {
  const { L, WL, HL } = b;
  return [
    { d: torsoCover(b, bottom - 4), fill: inner },
    {
      d: `M${L - 1} 81 C${L + 3} 77 50 76 52 76 L57.5 ${bottom} L${HL - 2} ${bottom} C${HL - 2} ${bottom - 8} ${WL - 1} 130 ${WL - 2} 124 Z`,
      mirror: true,
    },
    { d: "M52 76 L57.5 100 L50 90 L49.5 78 Z", fill: "shade", mirror: true },
  ];
}

function garment(slot: string, shape: string, b: Build): Shape[] {
  const { L, WL, WR, HL, HR } = b;
  switch (`${slot}:${shape}`) {
    case "top:tee":
      return [
        { d: torsoCover(b, 136) },
        { d: `M${L} 81 C${L - 6} 83 ${L - 9} 90 ${L - 10} 102 L${L - 1} 106 L${L + 3} 92 Z`, mirror: true },
        { d: "M52 77 C55 83 65 83 68 77", line: "trim", width: 1.6 },
      ];
    case "top:hoodie":
      return [
        { d: torsoCover(b, 148) },
        { d: `M${HL - 1} 141 L${HR + 1} 141 L${HR + 1} 148 L${HL - 1} 148 Z`, fill: "shade", flat: true },
        { d: "M48 116 L72 116 L75 134 L45 134 Z", fill: "shade", flat: true },
        ...longSleeve(b),
        { d: "M46 70 C46 84 74 84 74 70 C79 75 81 82 78 87 C70 93 50 93 42 87 C39 82 41 75 46 70 Z" },
        { d: "M55.5 88 L54.5 106", line: "trim", width: 1.4 },
        { d: "M64.5 88 L65.5 106", line: "trim", width: 1.4 },
      ];
    case "top:jacket":
      return [...jacketPanels(b, 146, "trim"), ...longSleeve(b)];
    case "bottom:pants":
      return pants(b, 228);
    case "bottom:shorts":
      return pants(b, 174);
    case "bottom:skirt":
      return [
        { d: `M${WL - 1} 128 L${WR + 1} 128 L${HR + 9} 182 C72 187 48 187 ${HL - 9} 182 Z` },
        {
          d: `M51 129 L46 185 M60 129 L60 187 M69 129 L74 185 M${HL - 4} 158 L${HR + 4} 158`,
          line: "trim",
          width: 1.1,
          opacity: 0.8,
        },
      ];
    case "outfit:kimono":
      return [
        {
          d: `M${L - 1} 81 C${L + 3} 77 50 76 53 77 L60 120 L60 212 L${HL - 10} 212 L${HL - 4} 150 C${HL - 2} 140 ${WL - 2} 130 ${WL - 2} 124 Z`,
          mirror: true,
        },
        { d: "M53 77 L60.5 119 L57.5 121 L49.5 80 Z", fill: "trim", mirror: true, flat: true },
        { d: `M${WL - 3} 118 L${WR + 3} 118 L${WR + 3} 133 L${WL - 3} 133 Z`, fill: "trim" },
        {
          d: `M${L} 81 C${L - 8} 84 ${L - 12} 94 ${L - 16} 120 L${L - 18} 146 L${L - 2} 146 L${L + 2} 106 Z`,
          mirror: true,
        },
      ];
    case "outfit:suit":
      return [
        ...pants(b, 228),
        ...jacketPanels(b, 150, "#f6f2ff"),
        { d: "M58.5 80 L61.5 80 L63 112 L60 116 L57 112 Z", fill: "trim" },
        ...longSleeve(b, false),
      ];
    case "shoes:sneakers":
      return [
        {
          d: `M${HL + 4} 224 L59 224 L59.5 236 C59.5 240 58 241 55 241 L${HL - 1} 241 C${HL - 4} 241 ${HL - 4} 236 ${HL} 233 Z`,
          mirror: true,
        },
        { d: `M${HL - 3.5} 238 L59.5 238 L59.5 242.5 L${HL - 3.5} 242.5 Z`, fill: "trim", mirror: true, flat: true },
      ];
    case "shoes:boots":
      return [
        {
          d: `M${HL + 3} 198 L59 198 L59.5 238 C59.5 241 58 242 55 242 L${HL - 1} 242 C${HL - 4} 242 ${HL - 4} 236 ${HL} 233 L${HL + 2} 206 Z`,
          mirror: true,
        },
        { d: `M${HL + 3} 198 L59 198 L59 203 L${HL + 2.6} 203 Z`, fill: "shade", mirror: true, flat: true },
      ];
  }
  return [];
}

// ---- head: hair, face, accessories ----

const HAIR_BACK: Record<string, string> = {
  short: "M39 40 C38 24 46 15 60 15 C74 15 82 24 81 40 L82 54 L76 52 L44 52 L38 54 Z",
  bob: "M36 40 C34 18 46 11 60 11 C74 11 86 18 84 40 L86 70 C80 74 76 72 74 70 L74 52 L46 52 L46 70 C44 72 40 74 34 70 Z",
  spiky: "M40 40 L35 57 L44 52 L76 52 L85 57 L80 40 Z",
  long: "M36 40 C33 16 46 9 60 9 C74 9 87 16 84 40 L90 128 C84 132 79 130 76 126 L74 60 L46 60 L44 126 C41 130 36 132 30 128 Z",
  ponytail:
    "M40 40 C39 22 47 14 60 14 C73 14 81 22 80 40 Z M76 22 C92 18 102 34 98 62 C96 80 90 96 84 104 C88 86 88 66 82 50 C80 42 78 32 76 22 Z",
};

const HAIR_FRONT: Record<string, string> = {
  short:
    "M38 46 C35 26 44 13 60 13 C76 13 85 26 82 46 L79 46 L77 36 L72 41 L69 32 L63 39 L58 30 L53 39 L47 32 L45 41 L41 36 L41 46 Z",
  bob: "M38 46 C36 22 46 13 60 13 C74 13 84 22 82 46 L79 40 C70 36 66 30 64 26 C60 33 50 38 41 40 Z",
  spiky:
    "M36 48 L30 34 L38 34 L33 18 L45 24 L46 8 L56 19 L62 4 L68 18 L77 8 L76 24 L88 18 L83 34 L91 34 L84 48 L80 40 L75 44 L71 33 L64 40 L58 31 L52 40 L46 33 L44 44 L39 40 Z",
  long: "M38 50 C35 22 46 12 60 12 C74 12 85 22 82 50 L79 66 L77 44 C71 40 67 32 65 27 C61 34 53 40 47 41 L43 44 L41 66 Z",
  ponytail: "M38 46 C36 24 46 13 60 13 C74 13 84 24 82 46 L80 40 C74 34 68 32 62 26 C58 32 48 36 41 38 L40 46 Z",
};

function Eyes({ a, hair }: { a: ItemAssets; hair: string }) {
  const iris = a.main ?? "#2ee6ff";
  const sharp = a.shape === "sharp";
  const one = (
    <>
      {sharp ? (
        <path d="M45 46 C47 41 54 41 57 44 C55 49.5 48 50.5 45 46 Z" fill="#fff" />
      ) : (
        <ellipse cx={51} cy={46.5} rx={4.6} ry={5.6} fill="#fff" />
      )}
      <ellipse cx={51.6} cy={sharp ? 45.6 : 47.2} rx={sharp ? 3 : 3.6} ry={sharp ? 3.6 : 4.6} fill={iris} />
      <ellipse cx={51.8} cy={sharp ? 46 : 48} rx={1.6} ry={sharp ? 2 : 2.5} fill={INK} />
      <circle cx={50.2} cy={sharp ? 44.4 : 45} r={1.25} fill="#fff" />
      <path
        d={sharp ? "M44.5 45.5 L49 41.6 L57.6 43.4" : "M45.6 42.6 C48 39.6 54 39.8 56.6 42.6"}
        fill="none"
        stroke={INK}
        strokeWidth={1.9}
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path d="M46 36.4 C49 35 53 35 56 36" fill="none" stroke={hair} strokeWidth={1.5} strokeLinecap="round" />
    </>
  );
  return (
    <g className={styles.eyes}>
      {one}
      <g transform={MIRROR}>{one}</g>
    </g>
  );
}

function Face({ eyes, hair }: { eyes: ItemAssets | undefined; hair: string }) {
  return (
    <>
      <ellipse cx={46.5} cy={54.5} rx={3.2} ry={1.4} fill="#ff7ab8" opacity={0.32} />
      <ellipse cx={73.5} cy={54.5} rx={3.2} ry={1.4} fill="#ff7ab8" opacity={0.32} />
      <path d="M60.6 51.6 L59.6 54" fill="none" stroke={INK} strokeWidth={0.9} strokeLinecap="round" opacity={0.55} />
      <path
        d="M57.4 59.2 C59 60.6 61 60.6 62.6 59.2"
        fill="none"
        stroke={INK}
        strokeWidth={1.2}
        strokeLinecap="round"
      />
      {eyes && <Eyes a={eyes} hair={hair} />}
    </>
  );
}

function accessory(shape: string, place: "neck" | "head"): Shape[] {
  if (place === "neck") {
    if (shape !== "scarf") return [];
    return [
      { d: "M64 84 L74 84 L72 112 L62 110 Z" },
      { d: "M44 73 C50 81 70 81 76 73 L78 82 C70 90 50 90 42 82 Z" },
      { d: "M62.6 104 L72.4 106", line: "shade", width: 1.6 },
    ];
  }
  switch (shape) {
    case "headphones":
      return [
        { d: "M36 44 C34 14 86 14 84 44 L80 44 C81 21 39 21 40 44 Z" },
        { d: "M33 37 L42 37 C44.5 37 44.5 57 42 57 L33 57 C30.5 57 30.5 37 33 37 Z", mirror: true },
        { d: "M33.5 41 L33.5 53", line: "trim", width: 1.8, mirror: true },
      ];
    case "visor":
      return [
        { d: "M37 39.5 L83 39.5 L85 51 L35 51 Z", flat: true, opacity: 0.82 },
        { d: "M41 42.5 L52 42.5", line: "#ffffff", width: 1.4, opacity: 0.7 },
      ];
    case "cat_ears":
      return [
        { d: "M41 31 L39 9 L55 20 Z", mirror: true },
        { d: "M43 26.5 L42.5 15 L51 21 Z", fill: "shade", flat: true, mirror: true },
      ];
  }
  return [];
}

// ---- aura (behind the figure, no outlines) ----

function Aura({ a, id }: { a: ItemAssets; id: string }) {
  const c = a.main ?? "#2ee6ff";
  const shape = a.shape ?? "glow";
  return (
    <g className={styles.aura}>
      <defs>
        <radialGradient id={`${id}-glow`} cx="50%" cy="52%" r="50%">
          <stop offset="0%" stopColor={c} stopOpacity={0.55} />
          <stop offset="60%" stopColor={c} stopOpacity={0.18} />
          <stop offset="100%" stopColor={c} stopOpacity={0} />
        </radialGradient>
      </defs>
      <ellipse cx={60} cy={128} rx={60} ry={124} fill={`url(#${id}-glow)`} />
      {shape === "glow" && <ellipse cx={60} cy={128} rx={50} ry={112} fill="none" stroke={c} strokeOpacity={0.45} />}
      {shape === "petals" &&
        PETALS.map(([x, y, r, s], i) => (
          <path
            key={i}
            d="M0 -4 C3 -2 3 2 0 4 C-3 2 -3 -2 0 -4 Z"
            transform={`translate(${x} ${y}) rotate(${r}) scale(${s})`}
            fill={i % 2 ? c : "#ffd1e8"}
            opacity={0.9}
          />
        ))}
      {shape === "prism" && (
        <g className={styles.prism}>
          <polygon points="60,6 114,128 60,246 6,128" fill="none" stroke={c} strokeWidth={1.4} strokeOpacity={0.8} />
          <polygon
            points="60,26 100,128 60,226 20,128"
            fill="none"
            stroke="#2ee6ff"
            strokeWidth={1}
            strokeOpacity={0.6}
          />
        </g>
      )}
    </g>
  );
}

const PETALS: [number, number, number, number][] = [
  [14, 40, 20, 1.1],
  [104, 64, -30, 0.9],
  [10, 150, 60, 1],
  [110, 170, 10, 1.2],
  [22, 220, -40, 0.8],
  [96, 22, 45, 0.8],
  [102, 230, 80, 1],
  [18, 96, -10, 0.7],
];

// ---- the component ----

const SKIN_DEFAULT = { main: "#f2c49f", shade: "#d99d74" };

export type AvatarCrop = "full" | "bust" | "top" | "bottom" | "feet";

const CROPS: Record<AvatarCrop, string> = {
  full: `0 0 ${W} ${H}`,
  bust: "20 4 80 80",
  top: "8 62 104 104",
  bottom: "10 122 100 120",
  feet: "22 188 76 60",
};

/** The crop that shows an item of slot best. */
export function cropFor(slot: string): AvatarCrop {
  switch (slot) {
    case "skin":
    case "hair":
    case "eyes":
    case "accessory":
      return "bust";
    case "top":
      return "top";
    case "bottom":
      return "bottom";
    case "shoes":
      return "feet";
  }
  return "full";
}

/** A full figure (City, profile, wardrobe), a head-and-shoulders bust (HUD,
 *  comments) or a close crop on one part (wardrobe tiles). */
export function Avatar({
  look,
  crop = "full",
  className,
  label,
}: {
  look: Look | null | undefined;
  crop?: AvatarCrop;
  className?: string;
  label?: string;
}) {
  // Plain ids: the markup is also used as a standalone SVG image (City).
  const id = "av" + useId().replace(/[^a-zA-Z0-9_-]/g, "");
  const clip = `${id}-cel`;
  const part = (slot: string) => look?.[slot]?.assets;
  const skin = part("skin");
  const build = BUILDS[part("body")?.shape ?? "a"] ?? BUILDS.a;
  const hair = part("hair");
  const pal = (a: ItemAssets | undefined): Palette => ({
    main: a?.main ?? "#8d87ad",
    shade: a?.shade ?? a?.main ?? "#625c84",
    trim: a?.trim ?? a?.shade ?? "#f6f2ff",
    skin: skin?.main ?? SKIN_DEFAULT.main,
    skinShade: skin?.shade ?? SKIN_DEFAULT.shade,
  });

  // A slot drawn in two places (hair behind and in front of the face) uses
  // its image layer once, at the front.
  const layer = (slot: string, shapes: Shape[], back = false) => {
    const a = part(slot);
    if (!a) return null;
    if (a.src) return back ? null : <image key={slot} href={a.src} x={0} y={0} width={W} height={H} />;
    return <Cel key={slot} shapes={shapes} pal={pal(a)} clip={clip} />;
  };
  const shaped = (slot: string) => layer(slot, garment(slot, part(slot)?.shape ?? "", build));
  const outfit = part("outfit");
  const accShape = part("accessory")?.shape ?? "";

  const viewBox = CROPS[crop];
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox={viewBox}
      className={`${styles.avatar} ${className ?? ""}`}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    >
      <defs>
        <clipPath id={clip} clipPathUnits="userSpaceOnUse">
          <polygon points={`66,0 ${W},0 ${W},${H} 50,${H}`} />
        </clipPath>
      </defs>
      {part("aura") && <Aura a={part("aura")!} id={id} />}
      {hair && HAIR_BACK[hair.shape ?? ""] && layer("hair", [{ d: HAIR_BACK[hair.shape ?? ""] }], true)}
      {skin?.src ? layer("skin", []) : <Cel shapes={bodyShapes(build)} pal={pal(undefined)} clip={clip} />}
      {shaped("shoes")}
      {!outfit && shaped("bottom")}
      {!outfit && shaped("top")}
      {shaped("outfit")}
      {layer("accessory", accessory(accShape, "neck"), true)}
      <Face eyes={part("eyes")} hair={hair?.shade ?? INK} />
      {hair && HAIR_FRONT[hair.shape ?? ""] && layer("hair", [{ d: HAIR_FRONT[hair.shape ?? ""] }])}
      {layer("accessory", accessory(accShape, "head"))}
    </svg>
  );
}
