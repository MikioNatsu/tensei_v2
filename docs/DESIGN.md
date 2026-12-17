# Tensei v2 — Design Spec (draft 1)

Status: **for approval**. Every decision below came from the Q&A on 2026-12-13.
Numbers marked ⚙️ are live-tunable from the admin panel (stored in DB, no redeploy).
Items marked ❓ are still open — see §17.

---

## 1. Vision

An anime streaming platform that **feels like a 2D anime game**.

- **Fast mode** — normal pages (catalog, anime, player, profile). Fast, SEO-friendly, the default landing.
- **City mode** — a side-scrolling, cel-shaded **neon anime city**. You walk your full-body avatar along a street and enter buildings that are the sections of the site.
- Both modes share one game layer: **Energy ⚡, Neon (soft currency), Crystals 💎, XP / Hunter rank, quests, cosmetics.**

Pillars: watching is the core loop · free users can always watch something · paying is a clear, game-like upgrade · everything feels alive (neon, motion, ghosts of other players).

### Scope
| In v2 | Not in v2 |
|---|---|
| Web (tensei.uz uz, ru.tensei.uz ru) | Telegram Mini App |
| Telegram bot | Android app |
| New admin panel (built from 0) | Gacha cards, group games, wiki, wrapped, advent… |
| Fandub studios + `/fadmin` analytics | Old admin dashboard (replaced) |
| Yuuki AI, news, schedule, comments | |

---

## 2. Economy overview

```
            so'm (InPay)
                │
                ▼
          ┌──────────┐   subscribe (190💎 / 390💎)   ┌──────────────┐
          │ Crystals │ ────────────────────────────▶ │ Premium / VIP│
          │    💎    │ ── energy refill, early ep ─┐ └──────────────┘
          └──────────┘ ── Epic/Legendary cosmetics │       ▲ direct InPay too
                                                   ▼
 watching, quests,  ┌──────────┐  Common/Rare   ┌──────────┐
 streak, levels ──▶ │   Neon   │ ─ cosmetics ─▶ │ Cosmetics│
                    └──────────┘ ─ +3⚡ (limited)└──────────┘
                                                   
 regen, quests, streak, sponsor clip, level-up ──▶ Energy ⚡ ──▶ episodes (3⚡ each)
```

Every movement of Neon, Crystals and Energy is written to one **ledger** (see §19); real money (so'm) is recorded in `payments`. Webhooks and rewards use idempotency keys so nothing is credited twice.

---

## 3. Energy ⚡

| Rule | Value ⚙️ |
|---|---|
| Cost of an episode | **3 ⚡** |
| Max energy — guest | **3** (= 1 episode) |
| Max energy — registered free user | **8** (= 2 episodes on a full bar) |
| Regeneration | **+1 every 2h** until max (≈12/day ≈ 4 episodes/day) |
| Unlock window | Once paid, the episode stays open **48h** ❓ — resume/rewatch free; after that it costs again |
| Overflow | Rewards may push energy **above max, up to 2× max (16)**. Regen only runs while below max |
| Level milestones | **+1 max energy every 10 levels**, cap +5 (→ max 13) |
| Premium / VIP | **Unlimited** (bar shows ∞) |
| Current episode | Always plays to the end, even if energy runs out meanwhile |

Computed lazily: store `energy`, `energy_at`; on read `energy += floor((now − energy_at) / 2h)` capped at max. No cron.

### Ways to get energy (free users)
| Source | Amount ⚙️ | Limit ⚙️ |
|---|---|---|
| Regen | +1 / 2h | to max |
| Login streak (D2, D4, D6) | +3 | per day |
| Daily quests | +1…+3 each | 3 dailies |
| Sponsor clip (15–30s) | +3 | 2 / day |
| Neon refill | +3 for 150 Neon | 2 / day |
| Crystal refill | +3 for 15💎, or fill to max for 25💎 | — |
| Level up | refill to max | per level |
| Referral (both sides) | +3 | per qualified friend |
| Signup bonus (guest → Telegram login) | +3 | once |

Rough free-user day: full bar (2 eps) + regen (4 eps) + streak/quest/clip/Neon ≈ **6–9 episodes** if active, **~4** if passive. Guest: **1 episode, then one every ~6h** — strong push to log in.

### Out of energy → "Recharge" screen (game-style modal)
Timer to next charge · Watch sponsor clip (+3) · Quests (shows open ones) · Neon refill · Crystal refill · Premium/VIP upsell card. Autoplay-next asks for confirmation before spending 3⚡.

---

## 4. Currencies

### Neon (soft, earned)
| Source | Neon ⚙️ |
|---|---|
| Episode completed (≥70% watched, web) | +5 |
| Daily quest | +20…+60 |
| Weekly chain step / chain finish | +50 / +300 |
| Streak D1 / D3 / D5 | 20 / 30 / 50 |
| Level up | 20 × level (cap 500) |
| Referral (inviter) | +50 |
| **Daily earn cap** | **400**, from watching only (quests, streak, level-ups and referrals are not capped) |

Sinks: Common/Rare cosmetics, +3⚡ refill (150, 2/day).

### Crystals 💎 (premium, bought)
`1💎 = 100 so'm` list price.

| Pack | Price | Bonus |
|---|---|---|
| 30💎 | 3 000 | — |
| 100💎 | 10 000 | — |
| 520💎 | 50 000 | +4% |
| 1 100💎 | 100 000 | +10% |

Uses: subscriptions, energy refill, unlock VIP-early episode (15💎), Epic/Legendary cosmetics. Payment: **InPay** only (port `billing/inpay.go` from tenseigo, incl. webhook + sweep).

---

## 5. Subscriptions

| | Free | **Premium** | **VIP** |
|---|---|---|---|
| Energy | ⚡ 8 max, 3/ep | ∞ | ∞ |
| Sponsor clips / recharge prompts | yes | none | none |
| New episodes | after 12h | after 12h | **immediately (12h early)** |
| Unlock early episode | 15💎 | 15💎 | included |
| Exclusive titles | — | — | **yes** |
| XP boost | ×1 | ×1.25 | ×1.5 |
| Monthly bonus | — | — | **+100💎**, monthly VIP outfit, animated frame, neon nameplate |
| Watch party host (phase 3) | — | — | **yes, carries 5 friends free** |
| Badge | — | Premium | VIP |
| Video quality | same for all | same | same |

No trial.

### Prices (so'm) ⚙️ — 3/6/12-month discount −10/−20/−30%
| Period | Premium | VIP | Premium in 💎 | VIP in 💎 |
|---|---|---|---|---|
| 1 month | 19 000 | 39 000 | 190 | 390 |
| 3 months | 51 000 | 105 000 | 510 | 1 050 |
| 6 months | 91 000 | 187 000 | 910 | 1 870 |
| 12 months | 159 000 | 327 000 | 1 590 | 3 270 |

Pay with InPay directly, or with Crystals.

Rules:
- A month is `subs.month_days` ⚙️ (30) days.
- Premium/VIP open episodes for free: the unlock is recorded (via `subscription`, 0⚡) so views still count.
- An early episode opened with 15💎 replaces the energy cost; it then stays open like any unlock.
- Same tier again → extends the end date.
- **Upgrade Premium → VIP**: remaining Premium days converted by value (`days × 19/39`) and added to the VIP period.
- VIP → Premium (buying Premium while VIP): Premium time queued after VIP ends.
- Expiry reminders in bot: 3 days and 1 day before. No refunds (admin can adjust manually, logged).
- VIP monthly 💎 granted on each 30-day anniversary of an active VIP (multi-month VIP gets it every month).

---

## 6. Progression — XP & Hunter rank

| XP source | XP ⚙️ | Cap ⚙️ |
|---|---|---|
| Episode completed (≥70%, web player) | 10 | — |
| Anime finished (all released eps) | 50 | — |
| Quests | 20–150 | — |
| Daily login | 10 (+streak day × 2) | — |
| Comment | 2 | 10 / day |
| Rating / review | 3 / 15 | 5 ratings, 1 review / day |
| Referral qualified | 100 | — |

Multiplied by tier boost. XP to next level = `50 + 25 × level` ⚙️.

| Rank | Levels |
|---|---|
| E | 1–9 |
| D | 10–19 |
| C | 20–34 |
| B | 35–49 |
| A | 50–69 |
| S | 70–89 |
| SS | 90+ |

Level rewards: every level → `20 × level` Neon (cap 500) + energy refill. Every 10 levels → cosmetic item + max energy +1 (cap +5). Rank-up → rank frame + city announcement (ghost avatar gets rank glow).

---

## 7. Quests

Reset: dailies 00:00 Asia/Tashkent; weeklies Monday 00:00.

- **Daily**: 3 random from pool (1 watch, 1 social or explore, 1 any).
- **Weekly**: 5 random + 1 **weekly story chain** (5 steps, narrated by Yuuki, big reward: 300 Neon + 10💎 + cosmetic shard).
- **Seasonal event quest** (admin-created, phase 2).

Pool (examples):
| Type | Quest | Reward |
|---|---|---|
| Watch | Watch 1 / 2 episodes | 20N +1⚡ / 40N +2⚡ |
| Watch | Try a genre you haven't watched this week | 40N, 30XP |
| Watch | Watch an episode from a studio you follow | 30N |
| Watch (weekly) | Finish an anime | 150N, 100XP |
| Social | Rate an anime / write a comment / follow a studio | 20N |
| Social | Get 3 likes on your comments | 40N |
| Explore | Visit 3 buildings in the City | 20N +1⚡ |
| Explore | Talk to Yuuki / check today's schedule / change outfit | 20N |

Bot-side watching counts for "start" quests only; "complete" quests need the web player (the bot can't see progress).

---

## 8. Daily login streak (7-day cycle)

| D1 | D2 | D3 | D4 | D5 | D6 | D7 |
|---|---|---|---|---|---|---|
| 20 N | +3 ⚡ | 30 N | +3 ⚡ | 50 N | +3 ⚡ | 10💎 + cosmetic shard |

Missing a day resets to D1. Claim on web (HUD) or bot button. **4 shards = 1 Epic item of choice** from the shard catalog ❓.

---

## 9. Avatar, cosmetics, shop

- **Full-body anime avatar**, cel-shaded neon. Layers: body (2 builds), skin tone, hair, eyes, outfit (top/bottom or full), shoes, accessory, aura/effect.
- Shown: City (walking), profile character sheet, comments (bust crop), ghost NPCs.
- Other cosmetics: profile frame, banner, nameplate colour, title, comment badge.

| Rarity | Price ⚙️ |
|---|---|
| Common | 300 Neon |
| Rare | 1 200 Neon |
| Epic | 80 💎 |
| Legendary | 200 💎 |

Shop: permanent basics + **weekly rotating 6 slots**. Other sources: level milestones, quests/chains, streak shards, VIP monthly set, Founder set (migrated users).

Built (phase 4): the weekly rotation is picked on its first view from the non-permanent shop items, seeded by the week (one legendary, a third epics, the rest rare), avoiding last week's items. An item's price is its own `price_neon`/`price_crystals` or else `shop.rarity_prices`. The shard catalog is every item flagged `shard_ok`. Level milestone items are granted on level-up; VIP items are wearable while VIP and drop off the avatar when it ends. The placeholder renderer and the art hand-off are described in `docs/ART.md`.

**Art pipeline risk:** consistent full-body characters across many outfits + walk animation is the hardest asset problem. Plan: generate with Higgsfield using a fixed character reference per body build; cut into parts and animate as **2D skeletal cut-out (Spine-style / PixiJS mesh)** rather than frame-by-frame walk cycles. First milestone = 1 body + 5 outfits proves the pipeline before we scale.

---

## 10. City mode ("Neon District")

- **Side-scroller**: horizontal parallax street, 6 depth layers (sky + moon, far skyline, mid buildings, street, foreground props, rain/holograms particles). Cel-shaded neon, day/dusk/night by Tashkent time.
- Controls: drag/swipe, ←/→ or A/D, tap a building to auto-walk and enter. Works on phones first.
- Tech: **PixiJS (WebGL)**, loaded only on `/city`. Fast-mode pages ship zero Pixi code. Texture atlases, WebP/AVIF, ≤ 2.5 MB first city load. `prefers-reduced-motion` → static illustrated hub with hotspots.

| Building | Opens |
|---|---|
| **Cinema** + giant **Schedule billboard** | Continue watching, catalog, top 10; today's releases on the billboard |
| **Fandub Guild Hall** | Studios, follow, studio pages |
| **Shop** | Cosmetics, weekly rotation |
| **Crystal Bank** (+ Premium/VIP Club floor) | Crystal packs, subscriptions |
| **Quest Board** | Daily/weekly quests, story chain |
| **Yuuki Café** | Yuuki AI chat, quest hints |
| **Your Apartment** | Avatar editor, wardrobe |
| **Newsstand** | News |

- **Ghost avatars**: recently active users (last 24h) walk around as NPCs with their outfits and rank glow; tap → mini profile. No realtime.
- **Audio**: synthwave BGM + UI SFX. **A/B test**: group A muted by default, group B music on after first tap. Metric: city session length + return rate.
- **Landing**: fast mode; big "Enter the City" button in header/home; user setting "Open City by default".

Built (phase 5): `/city` draws the street with PixiJS (imported only by the City page) and falls back to the still hub with `prefers-reduced-motion` or when WebGL fails. Avatars are drawn to images from the same SVG renderer as everywhere else. Ghosts are up to `city.ghosts.max` users seen in the last `city.ghosts.hours` (from `/me`, at most once per 5 minutes), never the viewer or banned users. Doors are counted once per building per Tashkent day (`POST /city/visit`, quest type `city_visit`). The music group is a stable hash of the user or guest id; a first-time visitor gets a guest identity on entry so they are in the test. `POST /city/session` (sent with `sendBeacon` on leave) stores the visit length with the group, for session length and return rate. The newsstand opened in 8a, the café in 8b and the guild in 8c. "Open City by default" is a browser setting: home sends the viewer to `/city` once per tab.

---

## 11. Fast mode, player, comments, profile

- Neon game **HUD** in the header everywhere: energy bar + timer, Neon, 💎, level ring + rank, quest bell.
- **Player**: HLS, signed links; skip OP/ED markers; autoplay next (free users confirm 3⚡ spend); **neon HUD overlay** — XP popups, quest progress toasts, energy bar; dub chosen on the episode page. Same quality for all.
- **Watch party** (phase 3): VIP hosts, anyone joins, up to 5 joiners watch **free** (no energy); sync + chat over WebSocket.
- **Comments**: per episode, optional timestamp link (`12:34` jumps the player), spoiler tag, likes, avatar bust + rank badge. XP capped.
- **Profile = character sheet**: full-body avatar, rank/level/XP bar, stats (episodes, hours, genre radar), badges, 3-anime showcase, lists (watching / planned / done / dropped), followed studios.


Built (phase 8a): **comments** belong to an anime and an episode number, not to one video, so every dub of the same episode shares one thread. Limits are `comments.rules` (length, posts per hour, minimum level, reports that hide a comment until staff look). Likes and reports are one per user; a hidden comment stays visible to its author. A comment, likes given and comment counts feed the quests `d_comment`, `d_likes` and `w_comments`, with XP capped like every social action. Staff see the reported queue (or every comment) under Admin → Comments and keep, delete or restore; each action is audited. **News**: staff write posts in Uzbek and Russian (Markdown, no raw HTML), as drafts, scheduled (a future `published_at`) or live, optionally pinned and tied to an anime; `/news` lists them by kind. **Schedule**: `/schedule` shows `schedule.days` Tashkent days of episodes already out and the next episode each airing show expects. The next episode comes from AniList every 30 minutes for shows with an AniList id (the worker's airing sync; off when `ANILIST_URL` is empty), and staff can type it on the anime page for the rest. Opening the schedule counts for the quest `d_schedule`.

Built (phase 8b): **Yuuki Café** (`/cafe`, the café door in the city). The Go API owns sign-in, history and limits: `yuuki.rules` sets questions per Tashkent day by tier (free, premium, VIP), the longest message, how many earlier turns Yuuki sees and how many days chats are kept (the worker deletes older ones). A question counts only when Yuuki answers, and clearing the chat hides it without giving questions back. Each answer counts for the quest `d_yuuki` (type `talk_yuuki`), now active. The API sends the question, recent turns, the user's first name and their open quests to `ai_service` (`POST /yuuki/chat`, shared key in `X-Internal-Key`); empty `YUUKI_URL` turns the café off. `ai_service` (Python, FastAPI) is ported from tenseigo: fixed rule replies for clear intents (greetings, 18+, video trouble, quests, account and payment questions, anime not in the catalog), catalog cards built from Postgres every 30 minutes, then OpenRouter → Groq → our own model in llama-server, and a guard that removes anime links not taken from the catalog. Site, support, bot and channel links come from settings, so none are hardcoded. TTS and the other old ai_service routes (wiki, character profiles, cut-outs) are not ported.

Built (phase 8c): **Fandub guild** (`/studios`, the guild door in the city) lists studios that are not archived, by followers, with how many anime they have out; `/studios/{slug}` shows a studio's anime with episode counts and the latest number. Only episodes that are published and already public count. **Follows**: a member can follow a studio or an anime. Unfollowing a studio keeps the row inactive, so the quest `d_follow` (type `follow_studio`) pays only on the very first follow. The profile sheet lists followed studios. **Ratings**: 1 to 10, one per user and anime, changeable; the first rating of each anime pays rating XP under its daily cap and counts for `d_rate`. The anime page shows the site average and count next to the follow and score buttons. The new daily quest `d_watch_followed` (finish an episode dubbed by a studio you follow) is only handed to users who follow at least one studio.
---

## 12. Telegram bot

- **Login** for the web (only Telegram accounts can register).
- **Notifications**: new episode (anime/studio follows), energy full, quests reset, streak about to break, subscription expiring, VIP monthly 💎.
- **Watch in bot**: sends episode video; costs 3⚡ like the web (same unlock window). Counts as "started".
- **Pay**: InPay links for crystals/subscriptions. **Daily claim** button + profile/energy card.
- **Search + inline mode** for sharing anime.
- Minimal admin commands only (the real admin is the web panel).

Built (phase 6): `cmd/bot` long-polls Telegram (one process per token); the worker queues notifications into `bot_outbox` every 2 minutes and sends them at `notify.rules.per_second`, each with a dedupe key so a scan never repeats a message. A user who blocks the bot is marked (`users.bot_blocked_at`) and gets nothing until they press Start again. Which kinds are on by default is `notify.kinds` (new quests are off); each user toggles them with `/notify`. New-episode messages go to users who watched or follow that anime, or follow the studio that dubbed it (phase 8c), when the episode becomes public to free users. **Website login through the bot** (for in-app browsers and phones where the Login Widget fails): the page gets a `t.me/<bot>?start=login_<code>` link and a secret cookie, the bot shows which browser asked and the user confirms, and the page, polling `GET /auth/bot`, receives the session once; requests expire after `bot.login_minutes`. **Watch in bot** opens the episode exactly like the website (`playback.Unlock`) and sends the video by its Telegram file id with `protect_content`; staff with the uploader role set a file id by sending the video to the bot with the caption `/setvideo <episode id>` (audited). Episodes without a file id get a link to the site. Deep links: `ref_<code>`, `a_<anime id>`, `e_<episode id>`. Staff commands: `/stats` (admin+), `/setvideo` (uploader, admin+).

---

## 13. Sponsor clips (rewarded)

- Admin uploads clips (local brands, partner channels): video, link, daily cap, start/end date, impressions target.
- Free users: watch 15–30s → +3⚡, max 2/day. Server issues a signed start token and only credits after the minimum duration has passed. Clicks/completions reported in admin.
- Premium/VIP never see them.

---

## 14. Anti-abuse

- Guest identity = signed cookie **+ IP hash + device fingerprint**; energy is kept on the linked set, so clearing cookies doesn't refill it.
- Registration = **Telegram login only**.
- Referral qualifies only if the friend watched 3 episodes and the Telegram account looks old enough: an admin sets the highest Telegram ID that counts as old (`referral.max_friend_tg_id`; 0 turns the check off) and moves it up over time.
- Daily caps on Neon/XP sources; suspicious accounts (many guests per IP, reward spikes) flagged in admin.

---

## 15. Referral

Friend logs in via your link + watches 3 episodes → **inviter**: +50 Neon, +100 XP, +3⚡; **friend**: +3⚡. Every **5 qualified friends → 3 days Premium**.

---

## 16. Admin (new, built from 0)

Roles: **Owner** (everything + money) · **Admin** (catalog, users, economy config) · **Moderator** (comments, bans, reports) · **Uploader** (episodes only). Studio roles stay separate (`/fadmin`).

Sections: Dashboard · Catalog (anime, episodes, HLS status, early window, VIP-exclusive flag) · Users (profile, ledger, grant/revoke, ban) · Payments (InPay, subscriptions) · **Economy config** (every ⚙️ number, with change log) · Quests (pool, chains, events) · Shop (items, rotation, prices) · Sponsor clips · Comments/reports · Fandub studios · News · Analytics (DAU, conversion free→paid, energy wall hits, A/B audio) · Audit log.

---

## 17. Open questions ❓

1. Unlock window: 48h after paying 3⚡ — OK? (You answered "3 energy" to this question, so I kept 48h as the default.)
2. ~~Should quest/level Neon count toward the 400/day cap?~~ Decided: only watching counts.
3. Shards: 4 shards = 1 Epic of choice — OK?
4. Migration of tenseigo **gacha cards** and old **cosmetics frames**: convert cards to Neon? keep frames as Legacy items?
5. ~~Referral "account older than 30 days"~~ Decided: an admin-set Telegram ID limit (see §14).
6. Fandub paid content (phase 2): does Bloom/Premium/VIP unlock studio-paid episodes? (In tenseigo it didn't.)

---

## 18. Architecture

Stack (same family as tenseigo, rewritten cleanly):
- **Go 1.26** modular monolith — chi, pgx v5 + sqlc, asynq (Redis) jobs
- **PostgreSQL 16**, **Redis 7**
- **Next.js (App Router)** web — fast mode + `/city` (PixiJS, lazy) + `/admin` + `/fadmin`
- **Python FastAPI** `ai_service` (Yuuki) — ported in phase 8b; TTS not ported
- FFmpeg → HLS → S3 (Vultr) + Cloudflare CDN, signed URLs
- Hosting: **same VPS, docker-compose**

```
tensei-v2/
├── cmd/{api,bot,worker,migrate}
├── internal/
│   ├── platform/   config, db, redis, queue, storage, auth, ratelimit, i18n
│   ├── economy/    ledger, energy, currency, subscriptions, pricing, config
│   ├── progress/   xp, levels, quests, streak, referral
│   ├── catalog/    anime, episodes, media (HLS), schedule, search
│   ├── social/     comments, follows, ratings, notifications
│   ├── avatar/     items, wardrobe, shop
│   ├── fandub/     studios, members, analytics (+ paid content, phase 2)
│   ├── sponsor/    clips, rewards
│   ├── payments/   inpay
│   ├── city/       ghosts feed, city state
│   ├── admin/      admin API, audit
│   └── bot/        telegram handlers
├── db/{migrations,queries}
├── web/            Next.js
├── ai_service/     Yuuki
└── docs/
```

Port from tenseigo (copy, then clean): `internal/auth` (JWT, cookie, Telegram initData), `internal/storage` (S3, ffmpeg), `internal/queue`, `billing/inpay.go`, episode media/signed HLS, fandub + studio + studiodash + follow, news, airing, yuuki/aiproxy, `ai_service/`, bot deeplink/nav helpers.
Not ported: cards, gacha, group/chatfun, party, floor, wrapped, advent, awards, wiki, sorank, devapi, embed, messenger, old admin.

---

## 19. Data model (core tables)

```
users(id, tg_id, username, lang, role, level, total_xp, founder, referred_by, created_at, last_seen_at, banned_at)
guest_clusters(id, energy, energy_at, user_id)   guests(key, cluster_id, ip_hash, fp_hash)   -- linked guests share energy
wallets(user_id, neon, crystals, energy, energy_at, energy_bonus_max)
ledger(id, user_id|guest_cluster_id, currency[neon|crystal|energy], delta, balance_after,
       reason, ref_type, ref_id, idem_key UNIQUE, actor_id, created_at)
economy_config(key, value jsonb, updated_by, updated_at) + economy_config_log
subscriptions(id, user_id, tier[premium|vip], starts_at, ends_at, source[inpay|crystal|referral|admin|migrated])
payments(id, user_id, provider, kind[crystals|sub], plan_key, amount_som, status, ext_id, idem_key, created_at)
episode_unlocks(viewer_key, episode_id, unlocked_at, expires_at, cost, via[energy|crystal|sub|party])
anime(id, slug, titles…, access_tier['',vip], …)   episodes(id, anime_id, fandub_id, number, hls_path, released_at, early_until, op/ed marks)
watch_progress(user_id, episode_id, seconds, percent, completed_at)
xp_events(user_id, source, amount, ref, created_at)
quests(id, kind[daily|weekly|chain|event], type, goal jsonb, reward jsonb, active)
user_quests(user_id, quest_id, period, progress, done_at, claimed_at)
streaks(user_id, day_index, last_claim_date)
referrals(inviter_id, friend_id, status, qualified_at)
items(id, slot, rarity, price_neon, price_crystal, assets jsonb, source)  user_items(user_id, item_id, acquired_via)
avatars(user_id, loadout jsonb)
shop_rotation(week, slot, item_id)
comments(id, anime_id, episode_number, user_id, body, ts_seconds, spoiler, likes, reports, hidden_at, deleted_at, created_at)   comment_likes, comment_reports
yuuki_messages(id, user_id, role[user|assistant], body, via, hidden_at, created_at)
news_posts(id, slug, kind, titles/summaries/bodies uz+ru, cover, anime_id, tags, source, pinned, published_at)
follows_anime, follows_studio, ratings
sponsor_clips(id, video, link, daily_cap, starts_at, ends_at)  sponsor_views(viewer_key, clip_id, token, started_at, credited_at)
fandubs, fandub_members, fandub_daily_stats   (+ phase 2: prices, purchases, studio wallet, payouts)
audit_log(actor_id, action, target, payload, created_at)
ab_assignments(viewer_key, experiment, variant)
```

---

## 20. API (first cut)

```
Auth      POST /auth/telegram · POST|GET /auth/bot (login through the bot) · POST /auth/logout · GET /me · POST /guest
Economy   GET /me/wallet · POST /energy/refill {kind: neon|crystal|crystal_full} · GET /me/ledger?before&limit
Unlock    POST /episodes/{id}/unlock {pay?: crystal} → {via, expires_at, spent, energy} (402 not_enough_energy) · GET /episodes/{id}/access
          GET /episodes/{id}/stream (signed HLS) · GET /anime/{id}/unlocks (viewer's open numbers)
Subs      GET /plans · POST /subscribe {tier, months, pay:inpay|crystal, return_to} · POST /crystals/checkout {pack, return_to}
Payments  GET /payments/{id} (polls InPay while pending) · POST /payments/inpay/webhook
Progress  POST /watch/progress → {newly_completed} · GET /me/continue · GET /me/progress (xp, level, rank)
Quests    GET /quests · POST /quests/{id}/claim · POST /streak/claim · POST /city/visit {building}
Sponsor   POST /sponsor/start → token · POST /sponsor/finish {token} · POST /sponsor/click {token}
Avatar    GET /items · GET /shop · POST /shop/buy · PUT /me/avatar
Catalog   GET /genres · /anime?genre&kind&status&year&q&sort&page&limit · /anime/{slug} · /episodes/latest · /schedule · /news
          (catalog responses are viewer-independent and cacheable; per-viewer state comes from the Unlock routes)
Social    GET/POST /anime/{slug}/episodes/{number}/comments?sort&before · DELETE /comments/{id} · POST /comments/{id}/like {liked}
          POST /comments/{id}/report {reason} · GET /news?kind&anime&page · GET /news/{slug} · POST /schedule/seen
          GET /studios · GET /studios/{slug} · POST|DELETE /follow/{studio|anime}/{id} · GET /me/follows · GET /me/anime/{id} (following, score)
          POST /rate {anime_id, score} (1 to 10) · anime detail carries rating {avg, count}
City      GET /city/ghosts
Yuuki     GET /yuuki?before (state, history, questions left) · POST /yuuki/chat {message, lang} (429 yuuki_limit, 503 yuuki_busy|yuuki_off) · DELETE /yuuki
Referral  GET /me/referral
Studio    /fadmin/* (ported)
Admin     /admin/* (users, catalog, news, comments, economy-config, quests, shop, sponsor, payments, analytics, audit)
```

---

## 21. Migration from tenseigo

One-way script (`cmd/migrate --from-tenseigo`):
- Users (tg_id, names, lang, roles → new roles), catalog, episodes (HLS paths reused), fandubs + members + follows, watch progress, comments.
- Active Premium/VIP → `subscriptions` with remaining days.
- So'm wallet → Crystals at **100 so'm = 1💎** (remainder → Neon 1:1 ❓).
- Everyone migrated gets the **Founder** badge + Founder outfit.
- Cards/gacha/cosmetics: see open question 4.
- Dry-run mode + report before the real run.

---

## 22. Phases

| # | Phase | Contents |
|---|---|---|
| 0 | Foundation | Repo, docker-compose, platform pkg (config/db/redis/auth/storage/queue), migrations, CI |
| 1 | Core watch + economy | Catalog, episodes/HLS, player, energy + unlocks, ledger, economy config, Telegram login, guest identity |
| 2 | Money | InPay, crystals, Premium/VIP, early window, VIP exclusives, recharge screen, sponsor clips |
| 3 | Game layer | XP/ranks, quests, streak, referral, HUD, profile character sheet |
| 4 | Avatar + shop | Avatar pipeline (Higgsfield → cut-out rig), wardrobe, shop rotation |
| 5 | City mode | PixiJS neon street, buildings, ghosts, audio A/B |
| 6 | Bot | Login, notifications, watch in bot, pay, daily claim, search/inline |
| 7 | Admin + fadmin | New admin, ported studio analytics |
| 8 | Yuuki, news, schedule, comments | Ports + Yuuki Café |
| 9 | Migration + launch | Dry run, real run, DNS switch |
| 10 | Later | Fandub paid content, watch party, seasonal events |

Phases 4–5 (art) run in parallel with 1–3 (backend) once the art pipeline is proven.
