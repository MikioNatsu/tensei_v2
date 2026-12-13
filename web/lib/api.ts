// Server-side reads of the public catalog. These responses are the same for
// every viewer, so they are cached; per-viewer data is fetched in the browser.
import "server-only";
import { cacheLife, cacheTag } from "next/cache";
import type { Anime, Genre, LatestEpisode, Page, Plans } from "./types";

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
