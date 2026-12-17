"use client";
// Shapes and helpers for the staff panel (/admin) and the studio pages
// (/fadmin). Keep in sync with internal/admin.
import { useCallback, useEffect, useState } from "react";
import { api, ApiFailure } from "./client";

export type Role = "owner" | "admin" | "moderator" | "uploader" | "user";

export type Section =
  | "dashboard"
  | "catalog"
  | "users"
  | "payments"
  | "economy"
  | "quests"
  | "shop"
  | "sponsor"
  | "studios"
  | "audit"
  | "news"
  | "comments";

export type Session = { role: Role; sections: Section[] };

// Mirrors auth.Role in Go. The API checks every call; these only decide
// which controls to show.
export const can = {
  upload: (r: Role) => r === "uploader" || r === "admin" || r === "owner",
  moderate: (r: Role) => r === "moderator" || r === "admin" || r === "owner",
  catalog: (r: Role) => r === "admin" || r === "owner",
  economy: (r: Role) => r === "admin" || r === "owner",
  money: (r: Role) => r === "owner",
  roles: (r: Role) => r === "owner",
};

export type Paged<T> = { items: T[]; total: number; page: number; limit: number };

// ---- dashboard ----

export type DayStat = {
  day: string;
  active: number;
  signups: number;
  starts: number;
  completes: number;
  energy_wall: number;
  revenue_som?: number;
  payments?: number;
};

export type Overview = {
  from: string;
  to: string;
  series: DayStat[];
  totals: {
    users: number;
    banned: number;
    premium: number;
    vip: number;
    bot_users: number;
    anime: number;
    episodes: number;
    transcoding: number;
  };
  conversion: { signups: number; paid: number };
  city_audio: { audio_group: string; sessions: number; avg_seconds: number; median_seconds: number }[];
  top_anime: { id: number; slug: string; title_uz: string; title_ru: string; starts: number; completes: number }[];
  busy_networks: { ip_hash: string; guests: number; clusters: number; user_ids: number[]; last_at: string }[];
  revenue?: PaySummary;
};

export type PaySummary = { som_period: number; paid_period: number; pending: number };

// ---- catalog ----

export type AnimeRow = {
  id: number;
  slug: string;
  title_uz: string;
  title_ru: string;
  poster_url: string;
  kind: string;
  status: string;
  year: number | null;
  access_tier: string;
  archived_at: string | null;
  updated_at: string;
  episodes: number;
  published: number;
};

export type AnimeFull = {
  id: number;
  slug: string;
  title_uz: string;
  title_ru: string;
  title_original: string;
  synopsis_uz: string;
  synopsis_ru: string;
  poster_url: string;
  banner_url: string;
  kind: string;
  status: string;
  year: number | null;
  season: string | null;
  episodes_total: number | null;
  age_rating: string;
  score: number | null;
  access_tier: string;
  mal_id: number | null;
  anilist_id: number | null;
  archived_at: string | null;
  next_episode_number: number | null;
  next_episode_at: string | null;
  airing_synced_at: string | null;
};

export type MediaState = "none" | "uploaded" | "processing" | "ready" | "failed";

export type EpisodeRow = {
  id: number;
  anime_id: number;
  fandub_id: number | null;
  fandub_name: string | null;
  number: number;
  title: string;
  hls_url: string;
  duration_seconds: number;
  op_start: number | null;
  op_end: number | null;
  ed_start: number | null;
  status: "draft" | "published";
  released_at: string | null;
  early_until: string | null;
  tg_file_id: string;
  media_state: MediaState;
  media_error: string;
};

export type AnimeDetail = { anime: AnimeFull; genre_ids: number[]; episodes: EpisodeRow[] };

export type AdminGenre = { id: number; slug: string; name_uz: string; name_ru: string };

export type Fandub = {
  id: number;
  slug: string;
  name: string;
  avatar_url: string;
  verified: boolean;
  description: string;
  archived_at: string | null;
  episodes: number;
  members: number;
};

export type Member = {
  role: "owner" | "editor" | "viewer";
  created_at: string;
  user_id: number;
  tg_id: number;
  username: string | null;
  first_name: string;
  last_name: string;
  photo_url: string;
};

// ---- users ----

export type UserRow = {
  id: number;
  tg_id: number;
  username: string | null;
  first_name: string;
  last_name: string;
  photo_url: string;
  role: Role;
  level: number;
  created_at: string;
  last_seen_at: string | null;
  banned_at: string | null;
};

export type AuditEntry = {
  id: number;
  actor_id: number | null;
  action: string;
  target_type: string;
  target_id: string;
  payload: unknown;
  created_at: string;
  actor_username: string | null;
  actor_name: string | null;
};

export type UserDetail = {
  user: UserRow & {
    lang: string;
    total_xp: number;
    founder: boolean;
    referred_by: number | null;
    ban_reason: string;
    bot_started_at: string | null;
    bot_blocked_at: string | null;
  };
  wallet: { neon: number; crystals: number; shards: number };
  energy: { current: number; max: number; unlimited: boolean };
  subscription: { tier: string; until: string | null; premium_until: string | null; vip_until: string | null };
  counts: { started: number; completed: number; items: number; invited: number; qualified: number; guests: number };
  /** Keys of the items the user owns. */
  items: string[];
  studios: { id: number; slug: string; name: string; role: string }[];
  subscriptions: { id: number; tier: string; days: number; source: string; starts_at: string; ends_at: string }[];
  payments?: PaymentRow[];
  audit: AuditEntry[];
};

export type LedgerRow = {
  id: number;
  currency: string;
  delta: number;
  balance_after: number;
  reason: string;
  ref_type: string;
  ref_id: string;
  created_at: string;
};

export type PaymentRow = {
  id: number;
  user_id: number;
  kind: string;
  plan_key: string;
  amount_som: number;
  crystals: number;
  tier: string;
  months: number;
  status: string;
  order_id: string;
  paid_at: string | null;
  created_at: string;
  username?: string | null;
  first_name?: string;
};

// ---- economy, quests, shop, sponsor ----

export type ConfigRow = {
  key: string;
  value: unknown;
  description: string;
  updated_by: number | null;
  updated_at: string;
  money: boolean;
};

export type ConfigLogRow = {
  id: number;
  key: string;
  old_value: unknown;
  new_value: unknown;
  created_at: string;
  username: string | null;
  first_name: string | null;
};

export type RewardIn = { neon?: number; energy?: number; xp?: number; crystals?: number; shards?: number };

export type Quest = {
  id: number;
  key: string;
  kind: string;
  category: string;
  type: string;
  goal: number;
  step: number;
  reward: RewardIn;
  title_uz: string;
  title_ru: string;
  story_uz: string;
  story_ru: string;
  active: boolean;
  starts_at: string | null;
  ends_at: string | null;
  claimed: number;
};

export type Item = {
  id: number;
  key: string;
  slot: string;
  rarity: string;
  name_uz: string;
  name_ru: string;
  source: string;
  permanent: boolean;
  shard_ok: boolean;
  level_req: number | null;
  price_neon: number | null;
  price_crystals: number | null;
  assets: unknown;
  sort: number;
  active: boolean;
  owners: number;
};

/** A rotation row: slot is the shop position, slot_2 the wardrobe slot. */
export type RotationItem = {
  slot: number;
  slot_2: string;
  id: number;
  key: string;
  rarity: string;
  name_uz: string;
  name_ru: string;
};

export type Rotation = { slots: number; weeks: { week: string; items: RotationItem[] }[] };

export type Sponsor = {
  id: number;
  title: string;
  video_url: string;
  link_url: string;
  duration_seconds: number;
  daily_cap: number;
  impressions_target: number;
  starts_at: string | null;
  ends_at: string | null;
  active: boolean;
  views: number;
  credited: number;
  clicks: number;
  views_today: number;
};

export type NewsRow = {
  id: number;
  slug: string;
  kind: string;
  title_uz: string;
  title_ru: string;
  pinned: boolean;
  published_at: string | null;
  updated_at: string;
  anime_id: number | null;
  author_name: string;
};

export type NewsFull = {
  id: number;
  slug: string;
  kind: string;
  title_uz: string;
  title_ru: string;
  summary_uz: string;
  summary_ru: string;
  body_uz: string;
  body_ru: string;
  cover_url: string;
  anime_id: number | null;
  tags: string[];
  source_name: string;
  source_url: string;
  pinned: boolean;
  published_at: string | null;
};

export type AdminComment = {
  id: number;
  anime_id: number;
  anime_slug: string;
  anime_title: string;
  episode_number: number;
  body: string;
  ts_seconds: number | null;
  spoiler: boolean;
  likes: number;
  reports: number;
  hidden_at: string | null;
  deleted_at: string | null;
  reviewed_at: string | null;
  created_at: string;
  user_id: number;
  first_name: string;
  username: string | null;
  banned_at: string | null;
};

export type CommentReport = {
  comment_id: number;
  reason: string;
  created_at: string;
  user_id: number;
  first_name: string;
  username: string | null;
};

// ---- studio (/fadmin) ----

export type MyStudio = {
  id: number;
  slug: string;
  name: string;
  avatar_url: string;
  verified: boolean;
  member_role: string;
};

export type StudioStats = {
  studio: { id: number; slug: string; name: string; avatar_url: string; verified: boolean; description: string };
  my_role: string;
  from: string;
  to: string;
  series: { day: string; starts: number; completes: number }[];
  episodes: {
    id: number;
    number: number;
    title: string;
    status: string;
    media_state: string;
    released_at: string | null;
    duration_seconds: number;
    anime_id: number;
    anime_slug: string;
    title_uz: string;
    title_ru: string;
    starts_period: number;
    completes_period: number;
    starts_total: number;
    completes_total: number;
  }[];
  viewers: { viewers: number; viewers_period: number };
  totals: { starts: number; completes: number; published: number };
};

// ---- loading ----

/** Turns anything thrown by api() into an ApiFailure. */
export function failure(e: unknown): ApiFailure {
  if (e instanceof ApiFailure) return e;
  return new ApiFailure(0, { code: "network", message: String(e) });
}

type Loaded<T> = { key: string; data: T | null; error: ApiFailure | null };

/**
 * GETs path and keeps the answer. A null path loads nothing. reload() asks
 * again (the old data stays on screen meanwhile); setData replaces the data
 * with what a write returned.
 */
export function useLoad<T>(path: string | null) {
  const [tick, setTick] = useState(0);
  const [res, setRes] = useState<Loaded<T>>({ key: "", data: null, error: null });
  const key = path === null ? "" : `${path}#${tick}`;

  useEffect(() => {
    if (path === null) return;
    let alive = true;
    api<T>(path).then(
      (data) => alive && setRes({ key, data, error: null }),
      (e) => alive && setRes((r) => ({ key, data: r.data, error: failure(e) })),
    );
    return () => {
      alive = false;
    };
  }, [path, key]);

  const reload = useCallback(() => setTick((t) => t + 1), []);
  const setData = useCallback((data: T) => setRes((r) => ({ ...r, data })), []);
  return { data: res.data, error: res.error, loading: path !== null && res.key !== key, reload, setData };
}

/** Builds a query string, dropping empty values. */
export function qs(params: Record<string, string | number | boolean | null | undefined>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === null || v === undefined || v === "" || v === false) continue;
    p.set(k, v === true ? "1" : String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}

/** "" -> null, "12" -> 12. For optional number fields. */
export function optNum(v: string): number | null {
  const t = v.trim();
  if (!t) return null;
  const n = Number(t);
  return Number.isFinite(n) ? n : null;
}

/** An ISO time as the value of an <input type="datetime-local">, in local time. */
export function toLocalInput(iso: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** The value of a datetime-local input as ISO, or null when empty. */
export function fromLocalInput(v: string): string | null {
  if (!v) return null;
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? null : d.toISOString();
}

export function userName(u: {
  username: string | null;
  first_name: string;
  last_name?: string;
  tg_id?: number;
}): string {
  const full = [u.first_name, u.last_name].filter(Boolean).join(" ");
  if (u.username) return full ? `${full} (@${u.username})` : `@${u.username}`;
  return full || (u.tg_id ? `tg ${u.tg_id}` : "?");
}
