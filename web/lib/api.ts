// Server-side reads of the public catalog. These responses are the same for
// every viewer, so they are cached; per-viewer data is fetched in the browser.
import "server-only";
import { cacheLife, cacheTag } from "next/cache";
import type {
  Anime,
  Genre,
  LatestEpisode,
  NewsPage,
  NewsPost,
  Page,
  Plans,
  Schedule,
  Studio,
  StudioPage,
} from "./types";

function origin(): string {
  return process.env.API_ORIGIN ?? "http://localhost:8080";
}

async function get<T>(path: string): Promise<T | null> {
  const res = await fetch(origin() + "/api/v1" + path, { headers: { Accept: "application/json" } });
  if (res.status === 404) return null;
  if (!res.ok) throw new Error(`API ${path}: ${res.status}`);
  return (await res.json()) as T;
}

export async function getGenres(): Promise<Genre[]> {
  "use cache";
  cacheLife("hours");
  cacheTag("genres");
  return (await get<{ items: Genre[] }>("/genres"))?.items ?? [];
}

export async function listAnime(query: string): Promise<Page> {
  "use cache";
  cacheLife("minutes");
  cacheTag("catalog");
  return (await get<Page>("/anime" + (query ? "?" + query : ""))) ?? { items: [], total: 0, page: 1, limit: 24 };
}

export async function getAnime(slug: string): Promise<Anime | null> {
  "use cache";
  cacheLife("minutes");
  cacheTag("catalog", "anime:" + slug);
  return get<Anime>("/anime/" + encodeURIComponent(slug));
}

export async function latestEpisodes(): Promise<LatestEpisode[]> {
  "use cache";
  cacheLife("minutes");
  cacheTag("catalog");
  return (await get<{ items: LatestEpisode[] }>("/episodes/latest"))?.items ?? [];
}

export async function getPlans(): Promise<Plans | null> {
  "use cache";
  cacheLife("minutes");
  cacheTag("plans");
  return get<Plans>("/plans");
}

export async function listNews(query: string): Promise<NewsPage> {
  "use cache";
  cacheLife("minutes");
  cacheTag("news");
  return (await get<NewsPage>("/news" + (query ? "?" + query : ""))) ?? { items: [], total: 0, page: 1, limit: 12 };
}

export async function getNews(slug: string): Promise<NewsPost | null> {
  "use cache";
  cacheLife("minutes");
  cacheTag("news", "news:" + slug);
  return get<NewsPost>("/news/" + encodeURIComponent(slug));
}

export async function getSchedule(): Promise<Schedule | null> {
  "use cache";
  cacheLife("minutes");
  cacheTag("schedule");
  return get<Schedule>("/schedule");
}

export async function listStudios(): Promise<Studio[]> {
  "use cache";
  cacheLife("minutes");
  cacheTag("studios");
  return (await get<{ items: Studio[] }>("/studios"))?.items ?? [];
}

export async function getStudio(slug: string): Promise<StudioPage | null> {
  "use cache";
  cacheLife("minutes");
  cacheTag("studios", "studio:" + slug);
  return get<StudioPage>("/studios/" + encodeURIComponent(slug));
}
