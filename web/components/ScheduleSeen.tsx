"use client";
// Opening the schedule moves the "look at today's schedule" quest.
import { useEffect, useRef } from "react";
import { api } from "@/lib/client";
import type { QuestProgress } from "@/lib/types";
import { useViewer } from "./providers";

export function ScheduleSeen() {
  const { me, celebrate } = useViewer();
  const sent = useRef(false);
  const signedIn = !!me?.user;
  useEffect(() => {
    if (!signedIn || sent.current) return;
    sent.current = true;
    api<{ quests: QuestProgress[] | null }>("/schedule/seen", { method: "POST" })
      .then((r) => {
        const done = (r.quests ?? []).filter((q) => q.done);
        if (done.length) celebrate({ xp: 0, neon: 0, energy: 0, crystals: 0, shards: 0, quests: done });
      })
      .catch(() => undefined);
  }, [signedIn, celebrate]);
  return null;
}
