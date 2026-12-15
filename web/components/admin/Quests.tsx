"use client";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { fromLocalInput, type Quest, type RewardIn, toLocalInput, useLoad } from "@/lib/admin";
import { useDict } from "../providers";
import { Badge, Check, ErrorBox, Field, Loading, Modal, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

const KINDS = ["daily", "weekly", "chain", "event"];
const CATS = ["watch", "social", "explore"];
const REWARDS = ["neon", "energy", "xp", "crystals", "shards"] as const;

export function rewardText(r: RewardIn): string {
  const icons: Record<string, string> = { neon: "N", energy: "⚡", xp: "XP", crystals: "💎", shards: "◆" };
  return REWARDS.filter((k) => r[k])
    .map((k) => `+${r[k]} ${icons[k]}`)
    .join(" ");
}

export function Quests() {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const list = useLoad<{ items: Quest[]; types: string[] }>("/admin/quests");
  const [edit, setEdit] = useState<Quest | "new" | null>(null);
  const [kind, setKind] = useState("");

  const items = (list.data?.items ?? []).filter((q) => !kind || q.kind === kind);

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.quests}</h1>
        <button type="button" className="btn" onClick={() => setEdit("new")}>
          {a.quests.newQuest}
        </button>
      </div>
      <div className={s.row} role="group" aria-label={a.quests.kind}>
        {["", ...KINDS].map((k) => (
          <button
            key={k || "all"}
            type="button"
            className={`btn ${k === kind ? "" : "btn-quiet"} ${s.small}`}
            aria-pressed={k === kind}
            onClick={() => setKind(k)}
          >
            {k ? a.quests.kinds[k] : a.common.all}
          </button>
        ))}
      </div>
      <ErrorBox error={list.error} onRetry={list.reload} />
      {!list.data && list.loading && <Loading />}
      {list.data && (
        <section className={`panel ${s.box}`}>
          {items.length === 0 ? (
            <p className={s.muted}>{a.common.empty}</p>
          ) : (
            <div className={s.scroll}>
              <table className={s.table}>
                <thead>
                  <tr>
                    <th>{a.quests.key}</th>
                    <th>{a.studios.name}</th>
                    <th>{a.quests.type}</th>
                    <th>{a.quests.reward}</th>
                    <th className={s.num}>{a.quests.claimed}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {items.map((q) => (
                    <tr key={q.id}>
                      <td>
                        <div className={s.mono}>{q.key}</div>
                        <span className={s.row}>
                          <Badge>{a.quests.kinds[q.kind] ?? q.kind}</Badge>
                          {!q.active && <Badge tone="sakura">{a.common.inactive}</Badge>}
                        </span>
                      </td>
                      <td>
                        {d.lang === "ru" ? q.title_ru : q.title_uz}
                        {(q.starts_at || q.ends_at) && (
                          <div className={s.hint}>
                            {f.date(q.starts_at)} → {f.date(q.ends_at)}
                          </div>
                        )}
                      </td>
                      <td>
                        <span className={s.mono}>{q.type}</span> × {q.goal}
                        {q.kind === "chain" && <span className={s.muted}> · #{q.step}</span>}
                      </td>
                      <td>{rewardText(q.reward)}</td>
                      <td className={s.num}>{f.n(q.claimed)}</td>
                      <td>
                        <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setEdit(q)}>
                          {a.common.edit}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}
      {edit && (
        <Modal title={edit === "new" ? a.quests.newQuest : edit.key} onClose={() => setEdit(null)}>
          <QuestForm
            initial={edit === "new" ? null : edit}
            types={list.data?.types ?? []}
            onDone={() => {
              setEdit(null);
              list.reload();
            }}
          />
        </Modal>
      )}
    </>
  );
}

function QuestForm({ initial, types, onDone }: { initial: Quest | null; types: string[]; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const [q, setQ] = useState(() => ({
    key: initial?.key ?? "",
    kind: initial?.kind ?? "daily",
    category: initial?.category ?? "watch",
    type: initial?.type ?? types[0] ?? "",
    goal: String(initial?.goal ?? 1),
    step: String(initial?.step ?? 0),
    title_uz: initial?.title_uz ?? "",
    title_ru: initial?.title_ru ?? "",
    story_uz: initial?.story_uz ?? "",
    story_ru: initial?.story_ru ?? "",
    active: initial?.active ?? true,
    starts_at: toLocalInput(initial?.starts_at ?? null),
    ends_at: toLocalInput(initial?.ends_at ?? null),
  }));
  const [reward, setReward] = useState<Record<string, string>>(() =>
    Object.fromEntries(REWARDS.map((k) => [k, initial?.reward[k] ? String(initial.reward[k]) : ""])),
  );
  const set = (patch: Partial<typeof q>) => setQ((x) => ({ ...x, ...patch }));
  const rewardLabels: Record<string, string> = {
    neon: a.quests.neon,
    energy: a.quests.energyR,
    xp: a.quests.xp,
    crystals: a.quests.crystalsR,
    shards: a.quests.shardsR,
  };

  return (
    <form
      className={s.form}
      onSubmit={async (e) => {
        e.preventDefault();
        const body = {
          ...q,
          goal: Number(q.goal),
          step: Number(q.step),
          starts_at: fromLocalInput(q.starts_at),
          ends_at: fromLocalInput(q.ends_at),
          reward: Object.fromEntries(
            Object.entries(reward)
              .filter(([, v]) => v.trim() !== "" && Number(v) !== 0)
              .map(([k, v]) => [k, Number(v)]),
          ),
        };
        const ok = await act.run(() =>
          api(initial ? `/admin/quests/${initial.id}` : "/admin/quests", { method: initial ? "PUT" : "POST", body }),
        );
        if (ok) onDone();
      }}
    >
      <div className={s.grid2}>
        <Field label={a.quests.key}>
          <input required disabled={!!initial} value={q.key} onChange={(e) => set({ key: e.target.value })} />
        </Field>
        <Field label={a.quests.kind}>
          <select value={q.kind} onChange={(e) => set({ kind: e.target.value })}>
            {KINDS.map((k) => (
              <option key={k} value={k}>
                {a.quests.kinds[k]}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.quests.category}>
          <select value={q.category} onChange={(e) => set({ category: e.target.value })}>
            {CATS.map((k) => (
              <option key={k} value={k}>
                {a.quests.categories[k]}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.quests.type}>
          <select value={q.type} onChange={(e) => set({ type: e.target.value })}>
            {types.map((t) => (
              <option key={t} value={t}>
                {t}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.quests.goal}>
          <input type="number" min={1} required value={q.goal} onChange={(e) => set({ goal: e.target.value })} />
        </Field>
        {q.kind === "chain" && (
          <Field label={a.quests.step}>
            <input type="number" min={0} value={q.step} onChange={(e) => set({ step: e.target.value })} />
          </Field>
        )}
        <Field label={a.quests.titleUz}>
          <input required value={q.title_uz} onChange={(e) => set({ title_uz: e.target.value })} />
        </Field>
        <Field label={a.quests.titleRu}>
          <input required value={q.title_ru} onChange={(e) => set({ title_ru: e.target.value })} />
        </Field>
        <Field label={a.quests.storyUz} wide>
          <textarea value={q.story_uz} onChange={(e) => set({ story_uz: e.target.value })} />
        </Field>
        <Field label={a.quests.storyRu} wide>
          <textarea value={q.story_ru} onChange={(e) => set({ story_ru: e.target.value })} />
        </Field>
        <Field label={a.common.from}>
          <input type="datetime-local" value={q.starts_at} onChange={(e) => set({ starts_at: e.target.value })} />
        </Field>
        <Field label={a.common.to}>
          <input type="datetime-local" value={q.ends_at} onChange={(e) => set({ ends_at: e.target.value })} />
        </Field>
      </div>
      <fieldset className={s.field}>
        <legend>{a.quests.reward}</legend>
        <div className={s.grid2}>
          {REWARDS.map((k) => (
            <Field key={k} label={rewardLabels[k]}>
              <input
                type="number"
                min={0}
                value={reward[k]}
                onChange={(e) => setReward((r) => ({ ...r, [k]: e.target.value }))}
              />
            </Field>
          ))}
        </div>
      </fieldset>
      <Check label={a.common.active} checked={q.active} onChange={(v) => set({ active: v })} />
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn" disabled={act.busy}>
          {initial ? a.common.save : a.common.create}
        </button>
      </div>
    </form>
  );
}
