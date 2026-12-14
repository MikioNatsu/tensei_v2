// The City street in PixiJS: six depth layers (sky, far skyline, mid
// buildings, the street with its doors and walkers, foreground props, rain),
// a camera that follows the player and simple walker AI for ghosts. Pure
// drawing code: everything it shows comes in through SceneOptions, and it
// reports back through the callbacks.

import { Application, Container, Graphics, Sprite, Text, Texture } from "pixi.js";
import { BUILDINGS, buildingX, type DayPart, doorX, WORLD, type BuildingKey } from "./buildings";

export type Walker = { id: number; name: string; rank: string; rankColor: string; image: HTMLImageElement };

export type SceneOptions = {
  parent: HTMLElement;
  signs: Record<BuildingKey, string>;
  fontDisplay: string;
  fontBody: string;
  player: HTMLImageElement;
  ghosts: Walker[];
  billboard: string;
  part: DayPart;
  /** The building whose door the player stands at (null: none). */
  onNear: (key: BuildingKey | null) => void;
  /** Auto-walk reached a door: go in. */
  onArrive: (key: BuildingKey) => void;
  onGhost: (id: number) => void;
};

export type SceneControl = {
  /** Walk to a building's door, then report onArrive. */
  walkTo: (key: BuildingKey) => void;
  /** Hold a direction (keyboard): -1 left, 1 right, 0 stop. */
  hold: (dir: -1 | 0 | 1) => void;
  destroy: () => void;
};

const INK = 0x140f2e;
const SPEED = 260; // world units per second
const GHOST_SPEED = 70;
const NEAR = 70; // distance to a door that counts as "at the door"
const WALKER_H = 150;

const SKY: Record<DayPart, [string, string, string]> = {
  night: ["#05040f", "#16113a", "#3b1f63"],
  dusk: ["#2a0f3a", "#b3126a", "#ffb05c"],
  day: ["#4b5bd8", "#9b8cff", "#ffd1e8"],
};

/** A seeded random source, so the skyline is the same on every visit. */
function rng(seed: number) {
  let s = seed >>> 0;
  return () => {
    s = (s * 1664525 + 1013904223) >>> 0;
    return s / 2 ** 32;
  };
}

function hex(c: string): number {
  return parseInt(c.replace("#", ""), 16);
}

function canvasTexture(w: number, h: number, draw: (g: CanvasRenderingContext2D) => void): Texture {
  const c = document.createElement("canvas");
  c.width = w;
  c.height = h;
  draw(c.getContext("2d")!);
  return Texture.from(c);
}

/** A soft round glow, tinted per use. */
function glowTexture(): Texture {
  return canvasTexture(128, 128, (g) => {
    const r = g.createRadialGradient(64, 64, 0, 64, 64, 64);
    r.addColorStop(0, "rgba(255,255,255,0.9)");
    r.addColorStop(0.4, "rgba(255,255,255,0.35)");
    r.addColorStop(1, "rgba(255,255,255,0)");
    g.fillStyle = r;
    g.fillRect(0, 0, 128, 128);
  });
}

type Mover = {
  sprite: Sprite;
  body: Container;
  x: number;
  target: number | null;
  facing: 1 | -1;
  phase: number;
  idle: number;
};

export async function createScene(o: SceneOptions): Promise<SceneControl> {
  const app = new Application();
  await app.init({
    resizeTo: o.parent,
    background: SKY[o.part][0],
    antialias: true,
    resolution: Math.min(window.devicePixelRatio || 1, 2),
    autoDensity: true,
  });
  o.parent.appendChild(app.canvas);
  app.canvas.setAttribute("aria-hidden", "true");

  const night = o.part === "night";
  const glow = glowTexture();
  const rand = rng(7);

  // ---- layers ----
  const sky = new Container();
  const far = new Container();
  const mid = new Container();
  const street = new Container();
  const front = new Container();
  const weather = new Container();
  app.stage.addChild(sky, far, mid, street, front, weather);

  // Sky: a gradient, the moon or sun, stars at night.
  const skySprite = new Sprite();
  let skyTexture: Texture | null = null;
  sky.addChild(skySprite);
  const orb = new Container();
  sky.addChild(orb);
  const drawSky = () => {
    const [a, b, c] = SKY[o.part];
    skyTexture?.destroy(true);
    skyTexture = canvasTexture(4, 256, (g) => {
      const lg = g.createLinearGradient(0, 0, 0, 256);
      lg.addColorStop(0, a);
      lg.addColorStop(0.6, b);
      lg.addColorStop(1, c);
      g.fillStyle = lg;
      g.fillRect(0, 0, 4, 256);
    });
    skySprite.texture = skyTexture;
    skySprite.width = app.screen.width;
    skySprite.height = app.screen.height;
  };
  {
    const halo = new Sprite(glow);
    halo.anchor.set(0.5);
    halo.scale.set(2.6);
    halo.tint = o.part === "day" ? 0xfff4cc : o.part === "dusk" ? 0xffb05c : 0xc79bff;
    halo.alpha = 0.6;
    const disc = new Graphics()
      .circle(0, 0, 34)
      .fill(o.part === "night" ? 0xf6f2ff : o.part === "dusk" ? 0xffc23d : 0xfff4cc)
      .stroke({ width: 3, color: INK, alpha: 0.4 });
    if (night) disc.circle(12, -8, 30).fill(SKY.night[1]); // a crescent
    orb.addChild(halo, disc);
    if (night) {
      const stars = new Graphics();
      for (let i = 0; i < 90; i++)
        stars
          .circle(rand() * 2400, rand() * 260, rand() * 1.4 + 0.4)
          .fill({ color: 0xffffff, alpha: 0.35 + rand() * 0.5 });
      sky.addChildAt(stars, 1);
    }
  }

  // Far skyline and mid buildings: silhouettes with lit windows.
  const skyline = (
    layer: Container,
    factor: number,
    tone: number,
    minH: number,
    maxH: number,
    lit: number,
    seed: number,
  ) => {
    const r = rng(seed);
    const span = WORLD.width * factor + 2600;
    const g = new Graphics();
    const win = new Graphics();
    let x = -200;
    while (x < span) {
      const w = 70 + r() * 110;
      const h = minH + r() * (maxH - minH);
      const top = WORLD.ground - h;
      g.rect(x, top, w, h + 200).fill(tone);
      if (r() < 0.25) g.rect(x + w * 0.4, top - 30, 4, 30).fill(tone); // antenna
      for (let wy = top + 14; wy < WORLD.ground - 20; wy += 18) {
        for (let wx = x + 10; wx < x + w - 12; wx += 16) {
          if (r() < lit)
            win.rect(wx, wy, 7, 9).fill({ color: r() < 0.7 ? 0xffc23d : 0x2ee6ff, alpha: 0.35 + r() * 0.4 });
        }
      }
      x += w + 6 + r() * 20;
    }
    layer.addChild(g, win);
  };
  const litBase = night ? 0.22 : o.part === "dusk" ? 0.14 : 0.04;
  skyline(far, 0.15, o.part === "day" ? 0x6b5fb8 : 0x1a1440, 160, 330, litBase * 0.8, 11);
  skyline(mid, 0.4, o.part === "day" ? 0x4a3f94 : 0x221a52, 120, 260, litBase, 23);

  // Holographic signs floating on the mid layer.
  const holos: Text[] = [];
  for (let i = 0; i < 5; i++) {
    const t = new Text({
      text: ["転生", "NEON", "アニメ", "TENSEI", "夜"][i],
      style: {
        fontFamily: o.fontDisplay,
        fontSize: 34,
        fontWeight: "800",
        fill: [0x2ee6ff, 0xff3d9a, 0xc79bff, 0x45ffb0, 0xffc23d][i],
        dropShadow: { alpha: 0.9, angle: 0, blur: 12, color: "#ff3d9a", distance: 0 },
      },
    });
    t.alpha = 0.55;
    t.position.set(300 + i * 520, 150 + (i % 2) * 70);
    mid.addChild(t);
    holos.push(t);
  }

  // ---- the street ----
  const ground = new Graphics();
  ground
    .rect(-400, WORLD.ground, WORLD.width + 800, 46)
    .fill(0x271f5c)
    .stroke({ width: 3, color: INK });
  ground.rect(-400, WORLD.ground + 46, WORLD.width + 800, 200).fill(0x110d2b);
  for (let x = -400; x < WORLD.width + 400; x += 120)
    ground.rect(x, WORLD.ground + 96, 60, 5).fill({ color: 0xa79fd2, alpha: 0.35 });
  for (let x = -400; x < WORLD.width + 400; x += 48)
    ground.rect(x, WORLD.ground + 2, 2, 42).fill({ color: INK, alpha: 0.35 });
  street.addChild(ground);

  const signText = (text: string, color: string, size: number) =>
    new Text({
      text,
      style: {
        fontFamily: o.fontDisplay,
        fontSize: size,
        fontWeight: "800",
        fill: color,
        stroke: { color: "#140f2e", width: 4 },
        dropShadow: { alpha: 1, angle: 0, blur: 14, color, distance: 0 },
      },
    });

  const signs: Text[] = [];
  BUILDINGS.forEach((b, i) => {
    const x = buildingX(i);
    const top = WORLD.ground - b.height;
    const r = rng(100 + i);
    const g = new Graphics();
    // Wall with a cel shadow on the right and an ink outline.
    g.rect(x, top, 300, b.height).fill(b.wall[0]);
    g.rect(x + 200, top, 100, b.height).fill(b.wall[1]);
    g.rect(x, top, 300, b.height).stroke({ width: 4, color: INK });
    // Roof cornice.
    g.rect(x - 10, top - 14, 320, 16)
      .fill(b.wall[1])
      .stroke({ width: 3, color: INK });
    // Windows.
    for (let wy = top + 40; wy < WORLD.ground - 150; wy += 46) {
      for (let wx = x + 26; wx < x + 280; wx += 64) {
        const on = r() < (night ? 0.6 : 0.3);
        g.rect(wx, wy, 34, 26)
          .fill(on ? (r() < 0.6 ? 0xffc23d : 0x8fd8ff) : 0x0c0a24)
          .stroke({ width: 2, color: INK });
      }
    }
    // The door, its light spilling on the pavement.
    const dx = doorX(i);
    const spill = new Sprite(glow);
    spill.anchor.set(0.5);
    spill.tint = hex(b.neon);
    spill.alpha = 0.5;
    spill.width = 240;
    spill.height = 60;
    spill.position.set(dx, WORLD.ground + 6);
    g.rect(dx - 34, WORLD.ground - 92, 68, 92)
      .fill(0x0c0a24)
      .stroke({ width: 3, color: INK });
    g.rect(dx - 28, WORLD.ground - 86, 56, 86).fill({ color: hex(b.neon), alpha: 0.28 });
    g.rect(dx - 46, WORLD.ground - 106, 92, 12)
      .fill(hex(b.neon))
      .stroke({ width: 3, color: INK });
    street.addChild(spill, g);
    // Accents per building.
    const acc = new Graphics();
    const n = hex(b.neon);
    switch (b.key) {
      case "cinema":
        // Marquee with bulbs and the schedule billboard on the roof.
        acc
          .rect(x + 20, WORLD.ground - 150, 260, 36)
          .fill(0x0c0a24)
          .stroke({ width: 3, color: INK });
        for (let bx = x + 28; bx < x + 280; bx += 16) acc.circle(bx, WORLD.ground - 154, 3).fill(0xfff4cc);
        acc
          .rect(x - 20, top - 150, 340, 120)
          .fill(0x0c0a24)
          .stroke({ width: 4, color: n });
        acc.rect(x + 40, top - 30, 8, 30).fill(INK);
        acc.rect(x + 252, top - 30, 8, 30).fill(INK);
        break;
      case "bank":
        acc
          .poly([x + 150, top + 20, x + 190, top + 60, x + 150, top + 110, x + 110, top + 60])
          .fill({ color: n, alpha: 0.85 })
          .stroke({ width: 3, color: INK });
        acc.rect(x + 20, top + 120, 260, 10).fill({ color: 0xffc23d, alpha: 0.8 });
        break;
      case "shop":
        acc
          .rect(x + 16, WORLD.ground - 160, 268, 52)
          .fill({ color: 0x0c0a24, alpha: 0.9 })
          .stroke({ width: 3, color: INK });
        for (let k = 0; k < 6; k++) acc.rect(x + 22 + k * 44, WORLD.ground - 160, 22, 20).fill(k % 2 ? n : 0xff3d9a);
        break;
      case "quests":
        acc
          .rect(x + 30, WORLD.ground - 170, 90, 60)
          .fill(0x6b4800)
          .stroke({ width: 3, color: INK });
        for (let k = 0; k < 3; k++) acc.rect(x + 40 + k * 26, WORLD.ground - 160, 18, 24).fill(0xfff4cc);
        break;
      case "cafe":
        acc
          .rect(x + 10, WORLD.ground - 150, 280, 20)
          .fill(n)
          .stroke({ width: 3, color: INK });
        for (let k = 0; k < 7; k++)
          acc.rect(x + 10 + k * 40, WORLD.ground - 130, 20, 14).fill({ color: n, alpha: 0.7 });
        break;
      case "apartment":
        for (let k = 0; k < 3; k++)
          acc
            .rect(x + 40, top + 60 + k * 90, 90, 10)
            .fill(0x45ffb0)
            .stroke({ width: 2, color: INK });
        break;
      case "guild":
        acc
          .roundRect(x + 236, WORLD.ground - 190, 24, 44, 12)
          .fill(n)
          .stroke({ width: 3, color: INK });
        acc.rect(x + 246, WORLD.ground - 146, 4, 30).fill(INK);
        break;
      case "newsstand":
        acc
          .rect(x + 20, WORLD.ground - 140, 120, 60)
          .fill(0xf6f2ff)
          .stroke({ width: 3, color: INK });
        for (let k = 0; k < 4; k++) acc.rect(x + 28, WORLD.ground - 132 + k * 12, 100, 4).fill(INK);
        break;
    }
    street.addChild(acc);
    // The neon sign.
    const sign = signText(o.signs[b.key], b.neon, 30);
    sign.anchor.set(0.5);
    sign.position.set(x + 150, b.key === "cinema" ? WORLD.ground - 132 : top + 26);
    if (sign.width > 270) sign.scale.set(270 / sign.width);
    street.addChild(sign);
    signs.push(sign);
    if (b.key === "cinema") {
      const board = new Text({
        text: o.billboard,
        style: {
          fontFamily: o.fontBody,
          fontSize: 22,
          fontWeight: "800",
          fill: "#f6f2ff",
          wordWrap: true,
          wordWrapWidth: 300,
          align: "center",
        },
      });
      board.anchor.set(0.5);
      board.position.set(x + 150, top - 90);
      if (board.height > 100) board.scale.set(100 / board.height);
      street.addChild(board);
    }
  });

  // ---- walkers ----
  const walkers = new Container();
  street.addChild(walkers);

  const makeWalker = (image: HTMLImageElement, x: number, ring?: number): Mover => {
    const body = new Container();
    const shadow = new Graphics().ellipse(0, 0, 34, 8).fill({ color: 0x05040f, alpha: 0.5 });
    if (ring !== undefined) {
      const g = new Sprite(glow);
      g.anchor.set(0.5);
      g.tint = ring;
      g.width = 120;
      g.height = 28;
      g.alpha = 0.8;
      body.addChild(g);
    }
    const sprite = new Sprite(Texture.from(image));
    sprite.anchor.set(0.5, 1);
    sprite.height = WALKER_H;
    sprite.scale.x = sprite.scale.y;
    body.addChild(shadow, sprite);
    body.position.set(x, WORLD.feet);
    walkers.addChild(body);
    return { sprite, body, x, target: null, facing: 1, phase: Math.random() * 6, idle: 0 };
  };

  const ghosts = o.ghosts.map((w, i) => {
    const m = makeWalker(w.image, 200 + ((i * 977) % (WORLD.width - 400)), hex(w.rankColor));
    m.body.alpha = 0.82;
    m.idle = Math.random() * 3;
    const tag = new Text({
      text: `${w.rank} · ${w.name}`,
      style: {
        fontFamily: o.fontBody,
        fontSize: 15,
        fontWeight: "700",
        fill: "#f6f2ff",
        stroke: { color: "#140f2e", width: 4 },
      },
    });
    tag.anchor.set(0.5, 1);
    tag.y = -WALKER_H - 6;
    m.body.addChild(tag);
    return { m, w };
  });

  const startX = doorX(0) - 160;
  const player = makeWalker(o.player, startX);
  walkers.addChild(player.body); // on top of ghosts

  // ---- foreground props ----
  const fr = rng(41);
  const props = new Graphics();
  for (let x = 140; x < WORLD.width * 1.25 + 1200; x += 520 + fr() * 200) {
    // Lamp post with a glowing head.
    props.rect(x, 330, 10, 300).fill(0x0c0a24).stroke({ width: 3, color: INK });
    props
      .rect(x - 30, 322, 70, 12)
      .fill(0x0c0a24)
      .stroke({ width: 3, color: INK });
    const lamp = new Sprite(glow);
    lamp.anchor.set(0.5);
    lamp.tint = night ? 0xffc23d : 0xfff4cc;
    lamp.alpha = night || o.part === "dusk" ? 0.9 : 0.25;
    lamp.scale.set(1.2);
    lamp.position.set(x + 5, 338);
    front.addChild(lamp);
    if (fr() < 0.5) {
      // A vending machine.
      const vx = x + 160;
      props.rect(vx, 520, 60, 100).fill(0xb3126a).stroke({ width: 3, color: INK });
      props.rect(vx + 8, 530, 44, 40).fill({ color: 0x8fd8ff, alpha: 0.8 });
    }
  }
  front.addChildAt(props, 0);

  // ---- rain ----
  const rain = new Graphics();
  weather.addChild(rain);
  const drops = Array.from({ length: night ? 140 : o.part === "dusk" ? 60 : 0 }, () => ({
    x: Math.random(),
    y: Math.random(),
    v: 0.6 + Math.random() * 0.6,
  }));

  // ---- camera and input ----
  let scale = 1;
  let viewW = 0;
  let camX = startX;
  const layout = () => {
    scale = app.screen.height / WORLD.height;
    viewW = app.screen.width / scale;
    drawSky();
    orb.position.set(app.screen.width * 0.78, app.screen.height * 0.16);
    for (const l of [far, mid, street, front]) l.scale.set(scale);
  };
  layout();
  app.renderer.on("resize", layout);

  let hold: -1 | 0 | 1 = 0;
  let near: BuildingKey | null = null;
  let arriveAt: BuildingKey | null = null;

  const toWorldX = (sx: number) => camX - viewW / 2 + sx / scale;

  // Drag: hold the pointer left or right of where it went down to walk.
  let drag: { x: number; y: number; t: number; moved: boolean } | null = null;
  let dragDir: -1 | 0 | 1 = 0;
  app.stage.eventMode = "static";
  app.stage.hitArea = app.screen;
  app.stage.on("pointerdown", (e) => {
    drag = { x: e.global.x, y: e.global.y, t: performance.now(), moved: false };
  });
  app.stage.on("globalpointermove", (e) => {
    if (!drag) return;
    const dx = e.global.x - drag.x;
    if (Math.abs(dx) > 12) {
      drag.moved = true;
      dragDir = dx > 0 ? 1 : -1;
      player.target = null;
      arriveAt = null;
    }
  });
  const up = (e: { global: { x: number; y: number } }) => {
    if (drag && !drag.moved && performance.now() - drag.t < 400) tap(e.global.x, e.global.y);
    drag = null;
    dragDir = 0;
  };
  app.stage.on("pointerup", up);
  app.stage.on("pointerupoutside", up);

  const tap = (sx: number, sy: number) => {
    const wx = toWorldX(sx);
    const wy = sy / scale;
    // A ghost under the finger?
    for (const { m, w } of ghosts) {
      if (Math.abs(m.x - wx) < 34 && wy > WORLD.feet - WALKER_H - 20 && wy < WORLD.feet + 10) {
        o.onGhost(w.id);
        return;
      }
    }
    // A building: walk to its door and go in.
    const i = BUILDINGS.findIndex((_, k) => wx >= buildingX(k) && wx <= buildingX(k) + 300);
    if (i >= 0 && wy >= WORLD.ground - BUILDINGS[i].height - 160 && wy <= WORLD.ground + 40) {
      walkTo(BUILDINGS[i].key);
      return;
    }
    // Elsewhere on the pavement: walk there.
    if (wy > WORLD.ground - 40) {
      player.target = Math.max(80, Math.min(WORLD.width - 80, wx));
      arriveAt = null;
    }
  };

  const walkTo = (key: BuildingKey) => {
    const i = BUILDINGS.findIndex((b) => b.key === key);
    if (i < 0) return;
    player.target = doorX(i);
    arriveAt = key;
  };

  // ---- the loop ----
  let t = 0;
  app.ticker.add((tk) => {
    // Capped so a stalled tab does not teleport, loose enough for 10 fps phones.
    const dt = Math.min(tk.deltaMS / 1000, 0.1);
    t += dt;

    // Player movement.
    const dir = hold || dragDir;
    let moving = false;
    if (dir !== 0) {
      player.x += dir * SPEED * dt;
      player.facing = dir;
      moving = true;
      player.target = null;
      arriveAt = null;
    } else if (player.target !== null) {
      const d = player.target - player.x;
      if (Math.abs(d) < 4) {
        player.x = player.target;
        player.target = null;
        if (arriveAt) {
          const k = arriveAt;
          arriveAt = null;
          o.onArrive(k);
        }
      } else {
        player.x += Math.sign(d) * Math.min(Math.abs(d), SPEED * dt);
        player.facing = d > 0 ? 1 : -1;
        moving = true;
      }
    }
    player.x = Math.max(80, Math.min(WORLD.width - 80, player.x));
    animate(player, moving, dt);

    // Ghosts wander: walk somewhere, idle a while, repeat.
    for (const { m } of ghosts) {
      if (m.idle > 0) {
        m.idle -= dt;
        animate(m, false, dt);
        continue;
      }
      if (m.target === null) m.target = 150 + Math.random() * (WORLD.width - 300);
      const d = m.target - m.x;
      if (Math.abs(d) < 3) {
        m.target = null;
        m.idle = 2 + Math.random() * 5;
        animate(m, false, dt);
      } else {
        m.x += Math.sign(d) * Math.min(Math.abs(d), GHOST_SPEED * dt);
        m.facing = d > 0 ? 1 : -1;
        animate(m, true, dt);
      }
    }

    // Which door is the player at?
    const at = BUILDINGS.findIndex((_, i) => Math.abs(doorX(i) - player.x) < NEAR);
    const nowNear = at >= 0 ? BUILDINGS[at].key : null;
    if (nowNear !== near) {
      near = nowNear;
      o.onNear(near);
    }

    // Camera follows the player, eased.
    const want = Math.max(viewW / 2, Math.min(WORLD.width - viewW / 2, player.x));
    camX += (want - camX) * Math.min(1, dt * 6);
    const left = camX - viewW / 2;
    street.x = -left * scale;
    front.x = -left * scale * 1.25;
    mid.x = -left * scale * 0.4;
    far.x = -left * scale * 0.15;

    // Neon flicker and floating holograms.
    signs.forEach((s, i) => {
      s.alpha = Math.sin(t * 3 + i * 1.7) > 0.985 ? 0.55 : 1;
    });
    holos.forEach((h, i) => {
      h.y = 150 + (i % 2) * 70 + Math.sin(t * 0.8 + i) * 8;
      h.alpha = 0.45 + Math.sin(t * 2 + i) * 0.12;
    });

    // Rain in screen space.
    rain.clear();
    const W = app.screen.width;
    const H = app.screen.height;
    for (const d of drops) {
      d.y += d.v * dt;
      if (d.y > 1) {
        d.y -= 1;
        d.x = Math.random();
      }
      rain.moveTo(d.x * W, d.y * H).lineTo(d.x * W - 3, d.y * H + 14);
    }
    if (drops.length) rain.stroke({ width: 1.2, color: 0x8fd8ff, alpha: 0.35 });
  });

  function animate(m: Mover, moving: boolean, dt: number) {
    m.phase += dt * (moving ? 11 : 2);
    m.body.x = m.x;
    const bob = moving ? Math.abs(Math.sin(m.phase)) * 5 : Math.sin(m.phase) * 1.2;
    m.sprite.y = -bob;
    m.sprite.rotation = moving ? Math.sin(m.phase) * 0.035 : 0;
    m.sprite.scale.x = Math.abs(m.sprite.scale.x) * m.facing;
  }

  return {
    walkTo,
    hold: (d) => {
      hold = d;
    },
    destroy: () => {
      app.renderer.off("resize", layout);
      app.destroy(true, { children: true, texture: true });
      glow.destroy(true);
    },
  };
}
