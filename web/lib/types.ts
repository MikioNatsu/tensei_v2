// Shapes returned by the Go API (/api/v1). Keep in sync with internal/*/handlers.go.

export type Lang = "uz" | "ru";

export type Genre = { id: number; slug: string; name_uz: string; name_ru: string };

export type Card = {
  id: number;
  slug: string;
  title_uz: string;
  title_ru: string;
  title_original: string;
  poster_url: string;
  kind: string;
  status: string;
  year: number | null;
  season: string | null;
  episodes_total: number | null;
  score: number | null;
  vip_only: boolean;
  views: number;
};

export type Page = { items: Card[]; total: number; page: number; limit: number };

export type Dub = {
  episode_id: number;
  fandub_slug: string | null;
  fandub_name: string | null;
  duration_seconds: number;
};

export type EpisodeNumber = {
  number: number;
  title: string;
  released_at: string | null;
  early_until: string | null;
  dubs: Dub[];
};

export type Anime = Omit<Card, never> & {
  synopsis_uz: string;
  synopsis_ru: string;
  banner_url: string;
  age_rating: string;
  genres: Genre[];
  episodes: EpisodeNumber[];
  /** The site's own 1-10 scores (score is the imported one). */
  rating: Rating;
};

export type Rating = { avg: number; count: number };

export type LatestEpisode = {
  id: number;
  anime_id: number;
  number: number;
  released_at: string | null;
  early_until: string | null;
  slug: string;
  title_uz: string;
  title_ru: string;
  poster_url: string;
  access_tier: string;
};

export type Energy = {
  current: number;
  max: number;
  next_at: string | null;
  full_at: string | null;
  unlimited: boolean;
};

export type User = {
  id: number;
  username: string | null;
  first_name: string;
  photo_url: string;
  lang: Lang;
  role: string;
  level: number;
  total_xp: number;
  founder: boolean;
};

export type Tier = "free" | "premium" | "vip";

export type Balances = { neon: number; crystals: number; shards?: number };

export type Subscription = {
  tier: Tier;
  until: string | null;
  premium_until: string | null;
  vip_until: string | null;
};

export type Me = {
  user: User | null;
  guest: boolean;
  tier: Tier;
  energy: Energy | null;
  /** Signed-in users only. */
  wallet?: Balances;
  subscription?: Subscription;
  game?: Game;
  /** What the user wears (signed-in users only). */
  avatar?: Look;
};

/** Level, rank and what is waiting to be claimed (the HUD). */
export type Game = {
  level: number;
  rank: string;
  total_xp: number;
  xp_into: number;
  xp_next: number;
  quests_ready: number;
  streak_ready: boolean;
};

export type Reward = { neon?: number; energy?: number; xp?: number; crystals?: number; shards?: number };

export type LevelUp = {
  from: number;
  to: number;
  rank: string;
  rank_up: boolean;
  neon: number;
  energy: number;
  /** Milestone cosmetics granted (item keys). */
  items?: string[];
};

export type QuestProgress = {
  id: number;
  kind: string;
  title_uz: string;
  title_ru: string;
  progress: number;
  goal: number;
  done: boolean;
};

/** What an action paid; shown as toasts. */
export type Rewards = {
  xp: number;
  neon: number;
  energy: number;
  crystals: number;
  shards: number;
  level?: number;
  level_up?: LevelUp;
  neon_capped?: boolean;
  anime_finished?: boolean;
  quests?: QuestProgress[];
};

export type Quest = {
  id: number;
  kind: "daily" | "weekly" | "chain";
  category: "watch" | "social" | "explore";
  type: string;
  step?: number;
  title_uz: string;
  title_ru: string;
  story_uz?: string;
  story_ru?: string;
  progress: number;
  goal: number;
  reward: Reward;
  done: boolean;
  claimed: boolean;
};

export type Streak = {
  day: number;
  next: number;
  claimed_today: boolean;
  run: number;
  best: number;
  rewards: Reward[];
  xp_base: number;
  xp_per_day: number;
};

export type Board = {
  daily: Quest[];
  weekly: Quest[];
  chain: Quest | null;
  chain_steps: number;
  daily_ends: string;
  weekly_ends: string;
  streak: Streak;
};

export type Profile = Game & {
  stats: { episodes: number; hours: number; anime_finished: number; quests_done: number };
  genres: { slug: string; name_uz: string; name_ru: string; episodes: number }[];
  finished: { id: number; slug: string; title_uz: string; title_ru: string; poster_url: string; finished_at: string }[];
  streak: Streak;
  since: string;
};

export type ReferralInfo = {
  code: string;
  pending: number;
  qualified: number;
  min_episodes: number;
  inviter: Reward;
  friend: Reward;
  bonus_friends: number;
  bonus_days: number;
  to_bonus: number;
};

export type Access = {
  state: "open" | "locked" | "early" | "vip_only";
  expires_at?: string;
  /** Energy to unlock; 0 = free for subscribers. */
  cost: number;
  /** Crystals that open an early episode for a non-VIP. */
  crystals?: number;
};

export type Unlock = {
  via: string;
  expires_at: string;
  spent: number;
  already: boolean;
  energy: Energy;
  crystals?: number;
};

export type CrystalPack = { key: string; crystals: number; som: number };

export type SubPlan = { tier: "premium" | "vip"; months: number; som: number; crystals: number };

export type Plans = {
  payments_enabled: boolean;
  crystal_packs: CrystalPack[];
  subscriptions: SubPlan[];
  early_unlock_crystals: number;
  early_hours: number;
  episode_cost: number;
  max_energy: number;
  vip_monthly_crystals: number;
  neon_refill: { amount: number; price: number; daily: number };
  crystal_refill: { amount: number; price: number; full_price: number };
  sponsor: { reward: number; daily: number; min_seconds: number };
  month_days: number;
};

export type Payment = {
  id: number;
  kind: "crystals" | "subscription";
  plan_key: string;
  amount_som: number;
  crystals: number;
  tier: "" | "premium" | "vip";
  months: number;
  status: "pending" | "paid" | "canceled" | "expired" | "failed";
  pay_url?: string;
  created_at: string;
  paid_at: string | null;
};

export type Wallet = Balances & {
  subscription: Subscription;
  energy: Energy;
  neon_refill_left: number;
};

export type Refilled = { added: number; paid: number; currency: string; energy: Energy; balances: Balances };

export type SponsorStart = {
  token: string;
  clip: { id: number; title: string; video_url: string; has_link: boolean; duration_seconds: number };
  watch_seconds: number;
  reward: number;
  left_today: number;
};

export type SponsorFinish = { added: number; energy: Energy; left_today: number };

export type Stream = {
  episode_id: number;
  anime_id: number;
  anime_slug: string;
  number: number;
  title: string;
  hls_url: string;
  duration_seconds: number;
  op_start: number | null;
  op_end: number | null;
  ed_start: number | null;
  expires_at: string;
  next_episode_id: number | null;
  position_seconds: number;
};

export type ContinueItem = {
  episode_id: number;
  anime_id: number;
  position_seconds: number;
  duration_seconds: number;
  completed_at: string | null;
  updated_at: string;
  number: number;
  slug: string;
  title_uz: string;
  title_ru: string;
  poster_url: string;
};

export type ApiError = { code: string; message: string; details?: unknown };

export type Applied = { status: Subscription; converted_seconds: number; bonus_crystals: number };

// ---- avatar + shop ----

export type Slot = "body" | "skin" | "hair" | "eyes" | "top" | "bottom" | "outfit" | "shoes" | "accessory" | "aura";
export type Rarity = "common" | "rare" | "epic" | "legendary";
export type ItemSource = "default" | "shop" | "level" | "quest" | "vip" | "founder";

/** How an item is drawn: a placeholder shape and colours, or an image layer. */
export type ItemAssets = { shape?: string; main?: string; shade?: string; trim?: string; src?: string };

export type Price = { neon?: number; crystals?: number };

export type Item = {
  key: string;
  slot: Slot;
  rarity: Rarity;
  name_uz: string;
  name_ru: string;
  source: ItemSource;
  price?: Price;
  shard_ok?: boolean;
  level_req?: number;
  assets: ItemAssets;
};

/** slot -> item key; "" leaves an optional slot empty. */
export type Loadout = Partial<Record<Slot, string>>;

/** A resolved loadout: enough to draw the avatar. */
export type Look = Partial<Record<string, { key: string; assets: ItemAssets }>>;

export type AvatarState = { loadout: Loadout; look: Look; owned: string[]; vip: boolean };

export type ShopView = {
  week: string;
  ends_at: string;
  rotation: Item[];
  permanent: Item[];
  shards: Item[];
  shard_price: number;
  owned: string[];
};

export type Purchase = { item: Item; balances: Balances };

export type CommentAuthor = {
  id: number;
  name: string;
  username: string | null;
  level: number;
  rank: string;
  /** Staff only. */
  role?: string;
  vip: boolean;
  look: Look;
};

export type Comment = {
  id: number;
  body: string;
  ts_seconds: number | null;
  spoiler: boolean;
  likes: number;
  liked: boolean;
  mine: boolean;
  hidden: boolean;
  created_at: string;
  author: CommentAuthor;
};

export type CommentPage = { items: Comment[]; total: number; next_before: number | null };

export type NewsAnime = { slug: string; title_uz: string; title_ru: string; poster_url?: string | null };

export type NewsCard = {
  slug: string;
  kind: string;
  title_uz: string;
  title_ru: string;
  summary_uz: string;
  summary_ru: string;
  cover_url: string;
  tags: string[];
  pinned: boolean;
  published_at: string;
  anime: NewsAnime | null;
};

export type NewsPost = NewsCard & {
  /** Markdown. */
  body_uz: string;
  body_ru: string;
  source_name: string;
  source_url: string;
  updated_at: string;
};

export type NewsPage = { items: NewsCard[]; total: number; page: number; limit: number };

export type ScheduleSlot = {
  anime_id: number;
  slug: string;
  title_uz: string;
  title_ru: string;
  title_original: string;
  poster_url: string;
  kind: string;
  vip_only: boolean;
  number: number;
  at: string;
  released: boolean;
  episodes_total: number | null;
};

export type Schedule = { today: string; days: { date: string; slots: ScheduleSlot[] }[] };

/** One line in the Yuuki Café chat. */
export type YuukiMessage = {
  id: number;
  role: "user" | "assistant";
  body: string;
  created_at: string;
};

/** GET /yuuki. */
export type YuukiState = {
  enabled: boolean;
  used: number;
  limit: number;
  max_length: number;
  resets_at: string;
  messages: YuukiMessage[]; // oldest first
  more: boolean;
};

/** POST /yuuki/chat. */
export type YuukiReply = {
  question: YuukiMessage;
  answer: YuukiMessage;
  used: number;
  limit: number;
  rewards: Rewards;
};

/** A studio card in the Fandub Guild Hall. */
export type Studio = {
  id: number;
  slug: string;
  name: string;
  avatar_url: string;
  verified: boolean;
  description: string;
  followers: number;
  anime_count: number;
};

export type StudioAnime = {
  id: number;
  slug: string;
  title_uz: string;
  title_ru: string;
  poster_url: string;
  kind: string;
  year: number | null;
  status: string;
  episodes: number;
  last_number: number;
  last_at: string;
};

export type StudioPage = Omit<Studio, "anime_count"> & { created_at: string; anime: StudioAnime[] };

export type Followed = { following: boolean; followers: number; quests?: QuestProgress[] };

export type MyFollows = {
  studios: { id: number; slug: string; name: string; avatar_url: string; verified: boolean }[];
  anime: { id: number; slug: string; title_uz: string; title_ru: string; poster_url: string }[];
};

export type AnimeState = { following: boolean; score: number | null };

export type Rated = { score: number; rating: Rating; rewards: Rewards };
