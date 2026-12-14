# Tensei web

Next.js app (App Router, Cache Components): the fast mode pages now; `/city` (PixiJS, phase 5), `/admin` and `/fadmin` later.

```bash
npm install
npm run dev     # http://localhost:3000 (Uzbek), http://ru.localhost:3000 (Russian)
npm run lint
npm run typecheck
npm run build   # standalone output for the Docker image
```

Run the Go API too (`make api` at the repo root, `make seed` for sample anime). The web app talks to it in two ways:

- Server Components read the public catalog from `API_ORIGIN` (default `http://localhost:8080`), cached with `use cache`.
- The browser calls same-origin `/api/v1/...` for everything per viewer (energy, unlocks, the player, login). `next.config.ts` rewrites `/api` to `API_ORIGIN`; in production nginx sends `/api` straight to the API.

## How it is put together

- **Language by host.** `proxy.ts` rewrites every page request to `app/[lang]/...`: `ru.` hosts get Russian, everything else Uzbek. URLs have no language prefix. Text lives in `lib/i18n.ts`.
- **Pages are cacheable.** Catalog data never depends on the viewer. Viewer state (`components/providers.tsx`) loads in the browser, so the static shell stays the same for everyone.
- **Telegram login** uses the Login Widget with the bot from `BOT_USERNAME` (served by `/api/v1/meta`). Set the site's domain on the bot with BotFather (`/setdomain`), or the widget will not load. Below the widget, **login through the bot** (`POST /api/v1/auth/bot`, then polling `GET /api/v1/auth/bot` every 2 s) works where the widget does not, such as browsers inside Telegram. The episode page links to the same episode in the bot (`t.me/<bot>?start=e_<id>`), and the profile's invite card shows a bot invite link too.
- **Guests** send a random device id (`X-Tensei-Device`, kept in localStorage) so clearing cookies does not reset energy.
- **Money pages.** `/premium` lists plans and crystal packs from `GET /api/v1/plans`, so prices and perks follow `economy_config`. InPay checkout sends the browser to InPay and back to `/payment/{id}`, which polls until the API settles the payment. The recharge panel (`components/Recharge.tsx`) shows under a locked episode when energy is short and in the HUD energy dialog: sponsor clip, Neon and crystal refills, and the Premium/VIP upsell.
- **Game pages.** `/quests` (daily and weekly quests, the 7-day login calendar, Yuuki's weekly story) and `/profile` (the character sheet: rank, XP, stats, genre radar, invite link) read `GET /api/v1/quests` and `/me/profile`. The HUD shows Neon, a quest bell that counts unclaimed rewards and an XP ring around the avatar from `/me`'s `game`. When the player reports a newly completed episode, the rewards come back with it and show as toasts (`components/Toasts.tsx`). A visitor arriving with `?ref=CODE` keeps the code in localStorage and sends it as `?ref=` on Telegram login.
- **Avatar.** `components/Avatar.tsx` draws the avatar from a `Look` (slot → item art); see `docs/ART.md`. `/wardrobe` tries items on and saves with `PUT /api/v1/me/avatar`; `/shop` is the cosmetics shop (`GET /shop`, `POST /shop/buy`, `POST /shop/redeem`). `/me` carries the viewer's `avatar`, which the HUD shows as a bust in the XP ring.
- **City.** `/city` (`components/city/`) is the PixiJS street: `scene.ts` draws it, `City.tsx` loads `GET /api/v1/city/ghosts`, records doors with `POST /city/visit` and the visit length with `POST /city/session`. PixiJS is a dynamic import there, so no other page loads it. `CityHub.tsx` is the still version for reduced motion or no WebGL; `CityDoor.tsx` is the home banner and the "open the City first" redirect; the music is synthesised in `audio.ts`.

This Next.js version ships its docs in `node_modules/next/dist/docs/`; read them before writing Next.js code (see `AGENTS.md`).
