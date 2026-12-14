# Avatar art pipeline

The avatar ships with a **placeholder renderer**: `web/components/Avatar.tsx` draws a cel-shaded vector figure from each worn item's `assets` (`{shape, main, shade, trim}`). It proves the wardrobe, the shop and every place an avatar shows (HUD bust, profile, later the City and comments) without waiting for art. Real art replaces it one item at a time.

## The canvas

Every layer shares one coordinate space: **120 × 250**, the figure centred on x = 60, feet on the bottom edge. The renderer crops it for small views:

| Crop | viewBox | Used for |
|---|---|---|
| full | `0 0 120 250` | profile, wardrobe stage, shop cards, City |
| bust | `20 4 80 80` | HUD ring, comments, hair/eyes/accessory tiles |
| top / bottom / feet | see `CROPS` in `Avatar.tsx` | wardrobe tiles |

Draw order, back to front: aura → hair (back) → body (legs, arms, torso, neck, ears, head) → shoes → bottom → top → outfit → neck accessory → face (eyes, brows, mouth) → hair (front) → head accessory. A full outfit hides top and bottom.

## Swapping in real art

An item whose `assets` has `src` is drawn as an image layer instead of the placeholder:

```json
{ "src": "https://cdn.example/avatar/hair_long_rose.png" }
```

- Export each layer as a transparent PNG or WebP at **480 × 1000** (4× the canvas), aligned to the same canvas so layers stack without offsets.
- Hair and accessories that sit both behind and in front of the head use one image drawn at the front position; split them into two items only if that looks wrong.
- Skin tones: either one image per tone (items `skin_1..4`), or a greyscale body tinted in the renderer later.
- Upload to the media bucket and set `items.assets` from the admin Shop screen (phase 7). Nothing in the code changes.

## Making the art (Higgsfield)

Consistency across many outfits is the hard part, so:

1. **Fix a reference per body build.** Generate one neutral front-facing character per build (`body_a` slim, `body_b` broad) in the house style (cel-shaded, thick ink outline, night-indigo palette with sakura, cyan and amber accents). Keep its seed and reference image and use them for every later generation.
2. **Generate outfits on the reference**, same pose, plain background, one outfit per image.
3. **Cut into layers** (background removal, then masks per slot) and align them on the 120 × 250 canvas.
4. **Animate as a cut-out rig** (Spine-style or PixiJS mesh) for the City walk cycle, rather than frame-by-frame walking.

The first milestone is **1 body + 5 outfits** through the whole pipeline (generate, cut, align, upload, wear in the wardrobe, walk in the City) before scaling up.

Generating art costs Higgsfield credits on the owner's account, so it is started by the owner, not automatically.
