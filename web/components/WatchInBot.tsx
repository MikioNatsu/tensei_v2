"use client";

import { useDict, useViewer } from "./providers";

/** Opens this episode in the Telegram bot, which sends the video there. */
export function WatchInBot({ episodeId, className }: { episodeId: number; className?: string }) {
  const d = useDict();
  const { telegramBot } = useViewer();
  if (!telegramBot) return null;
  return (
    <a
      className={className}
      href={`https://t.me/${telegramBot}?start=e_${episodeId}`}
      target="_blank"
      rel="noopener noreferrer"
    >
      {d.auth.watchInBot}
    </a>
  );
}
