"use client";
// Browser calls to the API. Same origin (/api is routed to the Go API), so the
// session and guest cookies travel automatically.
import type { ApiError } from "./types";

const DEVICE_KEY = "tsv2_device";

/** A random id kept in localStorage: lets the API keep one guest per device. */
export function deviceId(): string {
  try {
    let id = localStorage.getItem(DEVICE_KEY);
    if (!id) {
      id = crypto.randomUUID();
      localStorage.setItem(DEVICE_KEY, id);
    }
    return id;
  } catch {
    return "";
  }
}

export class ApiFailure extends Error {
  constructor(
    public status: number,
    public error: ApiError,
  ) {
    super(error.message);
  }
}

export async function api<T>(path: string, init?: { method?: string; body?: unknown }): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  const device = deviceId();
  if (device) headers["X-Tensei-Device"] = device;
  if (init?.body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch("/api/v1" + path, {
    method: init?.method ?? "GET",
    headers,
    body: init?.body === undefined ? undefined : JSON.stringify(init.body),
    credentials: "same-origin",
  });
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    throw new ApiFailure(res.status, data?.error ?? { code: "network", message: res.statusText });
  }
  return data as T;
}

/**
 * Sends a file as the raw request body, reporting progress (0 to 1). Used for
 * episode video uploads, which are too large for JSON.
 */
export function upload<T>(path: string, file: File, onProgress: (p: number) => void): Promise<T> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", "/api/v1" + path);
    xhr.withCredentials = true;
    xhr.setRequestHeader("Accept", "application/json");
    xhr.setRequestHeader("Content-Type", file.type || "application/octet-stream");
    const device = deviceId();
    if (device) xhr.setRequestHeader("X-Tensei-Device", device);
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded / e.total);
    };
    xhr.onload = () => {
      let data: { error?: ApiError } | null = null;
      try {
        data = JSON.parse(xhr.responseText);
      } catch {
        /* not JSON */
      }
      if (xhr.status >= 200 && xhr.status < 300) resolve(data as T);
      else reject(new ApiFailure(xhr.status, data?.error ?? { code: "network", message: xhr.statusText }));
    };
    xhr.onerror = () => reject(new ApiFailure(0, { code: "network", message: "upload failed" }));
    xhr.send(file);
  });
}
