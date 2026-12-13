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
};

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

export type Me = { user: User | null; guest: boolean; tier: string; energy: Energy | null };

export type Access = {
  state: "open" | "locked" | "early" | "vip_only";
  expires_at?: string;
  cost: number;
};

export type Unlock = {
  via: string;
  expires_at: string;
  spent: number;
  already: boolean;
  energy: Energy;
};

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
