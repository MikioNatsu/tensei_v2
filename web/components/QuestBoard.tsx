"use client";

import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/client";
import { fmt } from "@/lib/i18n";
import type { Board, Quest, Rewards, Streak } from "@/lib/types";
import { countdown } from "@/lib/time";
import { useNow } from "@/lib/use-now";
import { LoginButton } from "./Hud";
import { RewardChips } from "./RewardChips";
import { useDict, useViewer } from "./providers";
import styles from "./QuestBoard.module.css";

/** GET /quests for a signed-in viewer: streak, the weekly story, dailies and weeklies. */
export function QuestBoard() {
  const d = useDict();
  const { me, celebrate } = useViewer();
  const signedIn = !!me?.user;
  const [board, setBoard] = useState<Board | null>(null);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);

  const load = useCallback(() => {
    api<Board>("/quests")
      .then((b) => {
        setBoard(b);
        setFailed(false);
      })
      .catch(() => setFailed(true));
  }, []);

  useEffect(() => {
    if (signedIn) load();
  }, [signedIn, load]);

  const claim = async (key: string, path: string) => {
    setBusy(key);
    try {
      const out = await api<{ rewards: Rewards }>(path, { method: "POST" });
      celebrate(out.rewards);
    } catch {
      setFailed(true);
    } finally {
      setBusy(null);
      load();
    }
  };

  if (!me) return <div className={styles.skeleton} aria-hidden />;
  if (!signedIn) {
    return (
      <section className={`panel ${styles.gate}`}>
        <p>{d.quests.login}</p>
        <LoginButton />
      </section>
    );
  }
  if (!board) {
    return failed ? <p role="alert">{d.common.error}</p> : <div className={styles.skeleton} aria-hidden />;
  }
  return (
    <div className={styles.board}>
      {failed && <p role="alert">{d.quests.failed}</p>}
      <StreakStrip streak={board.streak} busy={busy === "streak"} onClaim={() => claim("streak", "/streak/claim")} />
      {board.chain ? (
        <ChainCard
          quest={board.chain}
          steps={board.chain_steps}
          busy={busy === "q" + board.chain.id}
          onClaim={() => claim("q" + board.chain!.id, `/quests/${board.chain!.id}/claim`)}
        />
      ) : (
        <p className={`panel ${styles.chainDone}`}>{d.quests.chainDone}</p>
      )}
      <div className={styles.lists}>
        <QuestList
          title={d.quests.daily}
          ends={board.daily_ends}
          quests={board.daily}
          busy={busy}
          onClaim={(q) => claim("q" + q.id, `/quests/${q.id}/claim`)}
        />
        <QuestList
          title={d.quests.weekly}
          ends={board.weekly_ends}
          quests={board.weekly}
          busy={busy}
          onClaim={(q) => claim("q" + q.id, `/quests/${q.id}/claim`)}
        />
      </div>
    </div>
  );
}

/** The 7-day login calendar; day 7 is the big prize. */
function StreakStrip({ streak, busy, onClaim }: { streak: Streak; busy: boolean; onClaim: () => void }) {
  const d = useDict();
  return (
    <section className={`panel ${styles.streak}`} aria-labelledby="streak-title">
      <div className={styles.streakHead}>
        <h2 id="streak-title">{d.quests.streak}</h2>
        <p>{d.quests.streakLead}</p>
        <p className={styles.runs}>
          <span>{fmt(d.quests.run, { n: streak.run })}</span>
          <span>{fmt(d.quests.best, { n: streak.best })}</span>
        </p>
      </div>
      <ol className={styles.days}>
        {streak.rewards.map((r, i) => {
          const day = i + 1;
          const claimed = day <= streak.day;
          const next = !streak.claimed_today && day === streak.next;
          const xp = streak.xp_base + streak.xp_per_day * day;
          return (
            <li
              key={day}
              className={`${styles.day} ${claimed ? styles.claimed : ""} ${next ? styles.next : ""} ${day === 7 ? styles.prize : ""}`}
              aria-current={next ? "step" : undefined}
            >
              <span className={styles.dayNo}>{fmt(d.quests.day, { n: day })}</span>
              <RewardChips reward={{ ...r, xp }} d={d} />
              {claimed && (
                <span className={styles.stamp} aria-label={d.quests.claimed}>
                  ✓
                </span>
              )}
            </li>
          );
        })}
      </ol>
      {streak.claimed_today ? (
        <p className={styles.done}>{d.quests.claimedToday}</p>
      ) : (
        <button type="button" className="btn" disabled={busy} onClick={onClaim}>
          {fmt(d.quests.claimDay, { n: streak.next })}
        </button>
      )}
    </section>
  );
}

function questTitle(q: Quest, lang: string): string {
  return lang === "ru" ? q.title_ru : q.title_uz;
}

/** The weekly story: Yuuki narrates the current step. */
function ChainCard({
  quest,
  steps,
  busy,
  onClaim,
}: {
  quest: Quest;
  steps: number;
  busy: boolean;
  onClaim: () => void;
}) {
  const d = useDict();
  const story = d.lang === "ru" ? quest.story_ru : quest.story_uz;
  return (
    <section className={`panel ${styles.chain}`} aria-labelledby="chain-title">
      <div className={styles.yuuki} aria-hidden>
        <span>Y</span>
      </div>
      <div className={styles.chainBody}>
        <h2 id="chain-title">{d.quests.chain}</h2>
        <ol className={styles.steps} aria-label={fmt(d.quests.chainStep, { s: quest.step ?? 1, n: steps })}>
          {Array.from({ length: steps }, (_, i) => (
            <li
              key={i}
              className={
                i + 1 < (quest.step ?? 1) || (i + 1 === quest.step && quest.claimed)
                  ? styles.stepDone
                  : i + 1 === quest.step
                    ? styles.stepNow
                    : ""
              }
            />
          ))}
        </ol>
        {story && (
          <blockquote className={styles.speech}>
            <p>{story}</p>
            <cite>{d.quests.yuuki}</cite>
          </blockquote>
        )}
        <QuestRow quest={quest} busy={busy} onClaim={onClaim} />
      </div>
    </section>
  );
}

function QuestList({
  title,
  ends,
  quests,
  busy,
  onClaim,
}: {
  title: string;
  ends: string;
  quests: Quest[];
  busy: string | null;
  onClaim: (q: Quest) => void;
}) {
  const d = useDict();
  const now = useNow(1000);
  return (
    <section className={`panel ${styles.list}`}>
      <header className={styles.listHead}>
        <h2>{title}</h2>
        <p>{fmt(d.quests.resetsIn, { t: countdown(ends, now) })}</p>
      </header>
      {quests.length === 0 ? (
        <p>{d.quests.empty}</p>
      ) : (
        <ul className={styles.quests}>
          {quests.map((q) => (
            <li key={q.id}>
              <QuestRow quest={q} busy={busy === "q" + q.id} onClaim={() => onClaim(q)} />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function QuestRow({ quest, busy, onClaim }: { quest: Quest; busy: boolean; onClaim: () => void }) {
  const d = useDict();
  const pct = Math.round((Math.min(quest.progress, quest.goal) / quest.goal) * 100);
  return (
    <div className={`${styles.quest} ${quest.claimed ? styles.questClaimed : ""}`}>
      <div className={styles.questText}>
        <p className={styles.questTitle}>{questTitle(quest, d.lang)}</p>
        <RewardChips reward={quest.reward} d={d} />
      </div>
      <div className={styles.meter}>
        <span className={styles.count}>
          {quest.progress}/{quest.goal}
        </span>
        <span
          className={styles.bar}
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={quest.goal}
          aria-valuenow={quest.progress}
          aria-label={questTitle(quest, d.lang)}
        >
          <span style={{ width: pct + "%" }} />
        </span>
      </div>
      {quest.claimed ? (
        <span className={styles.claimedTag}>{d.quests.claimed}</span>
      ) : (
        <button type="button" className="btn" disabled={!quest.done || busy} onClick={onClaim}>
          {d.quests.claim}
        </button>
      )}
    </div>
  );
}
