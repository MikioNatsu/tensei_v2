"use client";
import { useState } from "react";
import { api } from "@/lib/client";
import { useAdminDict } from "@/lib/admin-i18n";
import { type Item, optNum, type Rotation, useLoad } from "@/lib/admin";
import { fmt } from "@/lib/i18n";
import { useDict } from "../providers";
import { Badge, Check, ErrorBox, Field, Loading, Modal, useAction, useFormat } from "./ui";
import s from "./admin.module.css";

const SLOTS = ["body", "skin", "hair", "eyes", "top", "bottom", "outfit", "shoes", "accessory", "aura"];
const RARITIES = ["common", "rare", "epic", "legendary"];
const SOURCES = ["default", "shop", "level", "quest", "vip", "founder"];
const rarityTone: Record<string, string | undefined> = { rare: "cyan", epic: "premium", legendary: "amber" };

export function Shop() {
  const a = useAdminDict();
  const [tab, setTab] = useState<"items" | "rotation">("rotation");
  const items = useLoad<{ items: Item[] }>("/admin/items");

  return (
    <>
      <div className={s.head}>
        <h1>{a.nav.shop}</h1>
        <div className={s.row} role="tablist">
          {(["rotation", "items"] as const).map((t) => (
            <button
              key={t}
              type="button"
              role="tab"
              aria-selected={tab === t}
              className={`btn ${tab === t ? "" : "btn-quiet"} ${s.small}`}
              onClick={() => setTab(t)}
            >
              {t === "items" ? a.shop.items : a.shop.rotation}
            </button>
          ))}
        </div>
      </div>
      <ErrorBox error={items.error} onRetry={items.reload} />
      {!items.data && items.loading && <Loading />}
      {items.data && tab === "items" && <Items items={items.data.items} onChanged={items.reload} />}
      {items.data && tab === "rotation" && <RotationEditor items={items.data.items} />}
    </>
  );
}

function Items({ items, onChanged }: { items: Item[]; onChanged: () => void }) {
  const a = useAdminDict();
  const d = useDict();
  const f = useFormat();
  const [edit, setEdit] = useState<Item | "new" | null>(null);
  const [slot, setSlot] = useState("");
  const shown = items.filter((i) => !slot || i.slot === slot);

  return (
    <section className={`panel ${s.box}`}>
      <div className={s.toolbar}>
        <Field label={a.shop.slot}>
          <select value={slot} onChange={(e) => setSlot(e.target.value)}>
            <option value="">{a.common.all}</option>
            {SLOTS.map((x) => (
              <option key={x} value={x}>
                {x}
              </option>
            ))}
          </select>
        </Field>
        <button type="button" className="btn" onClick={() => setEdit("new")}>
          {a.shop.newItem}
        </button>
      </div>
      <div className={s.scroll}>
        <table className={s.table}>
          <thead>
            <tr>
              <th>{a.shop.key}</th>
              <th>{a.studios.name}</th>
              <th>{a.shop.source}</th>
              <th className={s.num}>{a.shop.priceNeon}</th>
              <th className={s.num}>{a.shop.priceCrystals}</th>
              <th className={s.num}>{a.shop.owners}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {shown.map((i) => (
              <tr key={i.id}>
                <td>
                  <div className={s.mono}>{i.key}</div>
                  <span className={s.row}>
                    <Badge>{i.slot}</Badge>
                    <Badge tone={rarityTone[i.rarity]}>{a.shop.rarities[i.rarity] ?? i.rarity}</Badge>
                    {!i.active && <Badge tone="sakura">{a.common.inactive}</Badge>}
                  </span>
                </td>
                <td>{d.lang === "ru" ? i.name_ru : i.name_uz}</td>
                <td>
                  {a.shop.sources[i.source] ?? i.source}
                  {i.permanent && <div className={s.hint}>{a.shop.permanent}</div>}
                  {i.level_req !== null && (
                    <div className={s.hint}>
                      {a.shop.levelReq}: {i.level_req}
                    </div>
                  )}
                </td>
                <td className={s.num}>{f.n(i.price_neon)}</td>
                <td className={s.num}>{f.n(i.price_crystals)}</td>
                <td className={s.num}>{f.n(i.owners)}</td>
                <td>
                  <button type="button" className={`btn btn-quiet ${s.small}`} onClick={() => setEdit(i)}>
                    {a.common.edit}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {edit && (
        <Modal title={edit === "new" ? a.shop.newItem : edit.key} onClose={() => setEdit(null)}>
          <ItemForm
            initial={edit === "new" ? null : edit}
            onDone={() => {
              setEdit(null);
              onChanged();
            }}
          />
        </Modal>
      )}
    </section>
  );
}

function ItemForm({ initial, onDone }: { initial: Item | null; onDone: () => void }) {
  const a = useAdminDict();
  const act = useAction();
  const str = (v: number | null | undefined) => (v === null || v === undefined ? "" : String(v));
  const [x, setX] = useState(() => ({
    key: initial?.key ?? "",
    slot: initial?.slot ?? "accessory",
    rarity: initial?.rarity ?? "common",
    name_uz: initial?.name_uz ?? "",
    name_ru: initial?.name_ru ?? "",
    source: initial?.source ?? "shop",
    permanent: initial?.permanent ?? false,
    shard_ok: initial?.shard_ok ?? false,
    level_req: str(initial?.level_req),
    price_neon: str(initial?.price_neon),
    price_crystals: str(initial?.price_crystals),
    assets: JSON.stringify(initial?.assets ?? {}, null, 2),
    sort: str(initial?.sort ?? 0),
    active: initial?.active ?? true,
  }));
  const [jsonError, setJsonError] = useState("");
  const set = (patch: Partial<typeof x>) => setX((v) => ({ ...v, ...patch }));

  return (
    <form
      className={s.form}
      onSubmit={async (e) => {
        e.preventDefault();
        let assets: unknown;
        try {
          assets = JSON.parse(x.assets || "{}");
        } catch (err) {
          setJsonError(fmt(a.eco.badJson, { message: (err as Error).message }));
          return;
        }
        setJsonError("");
        const body = {
          ...x,
          assets,
          level_req: optNum(x.level_req),
          price_neon: optNum(x.price_neon),
          price_crystals: optNum(x.price_crystals),
          sort: optNum(x.sort) ?? 0,
        };
        const ok = await act.run(() =>
          api(initial ? `/admin/items/${initial.id}` : "/admin/items", { method: initial ? "PUT" : "POST", body }),
        );
        if (ok) onDone();
      }}
    >
      <div className={s.grid2}>
        <Field label={a.shop.key}>
          <input required disabled={!!initial} value={x.key} onChange={(e) => set({ key: e.target.value })} />
        </Field>
        <Field label={a.shop.slot}>
          <select value={x.slot} onChange={(e) => set({ slot: e.target.value })}>
            {SLOTS.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.shop.rarity}>
          <select value={x.rarity} onChange={(e) => set({ rarity: e.target.value })}>
            {RARITIES.map((v) => (
              <option key={v} value={v}>
                {a.shop.rarities[v]}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.shop.source}>
          <select value={x.source} onChange={(e) => set({ source: e.target.value })}>
            {SOURCES.map((v) => (
              <option key={v} value={v}>
                {a.shop.sources[v]}
              </option>
            ))}
          </select>
        </Field>
        <Field label={a.shop.nameUz}>
          <input required value={x.name_uz} onChange={(e) => set({ name_uz: e.target.value })} />
        </Field>
        <Field label={a.shop.nameRu}>
          <input required value={x.name_ru} onChange={(e) => set({ name_ru: e.target.value })} />
        </Field>
        <Field label={a.shop.priceNeon}>
          <input type="number" min={0} value={x.price_neon} onChange={(e) => set({ price_neon: e.target.value })} />
        </Field>
        <Field label={a.shop.priceCrystals}>
          <input
            type="number"
            min={0}
            value={x.price_crystals}
            onChange={(e) => set({ price_crystals: e.target.value })}
          />
        </Field>
        <Field label={a.shop.levelReq}>
          <input type="number" min={1} value={x.level_req} onChange={(e) => set({ level_req: e.target.value })} />
        </Field>
        <Field label={a.shop.sort}>
          <input type="number" value={x.sort} onChange={(e) => set({ sort: e.target.value })} />
        </Field>
        <Field label={a.shop.assets} wide>
          <textarea
            className="code"
            spellCheck={false}
            value={x.assets}
            onChange={(e) => set({ assets: e.target.value })}
          />
        </Field>
      </div>
      <div className={s.chips}>
        <Check label={a.shop.permanent} checked={x.permanent} onChange={(v) => set({ permanent: v })} />
        <Check label={a.shop.shardOk} checked={x.shard_ok} onChange={(v) => set({ shard_ok: v })} />
        <Check label={a.common.active} checked={x.active} onChange={(v) => set({ active: v })} />
      </div>
      {jsonError && <p className={s.error}>{jsonError}</p>}
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button type="submit" className="btn" disabled={act.busy}>
          {initial ? a.common.save : a.common.create}
        </button>
      </div>
    </form>
  );
}

function RotationEditor({ items }: { items: Item[] }) {
  const a = useAdminDict();
  const rotation = useLoad<Rotation>("/admin/rotation");
  if (rotation.error && !rotation.data) return <ErrorBox error={rotation.error} onRetry={rotation.reload} />;
  if (!rotation.data) return <Loading />;
  const { slots, weeks } = rotation.data;
  return (
    <div className={s.twoCol}>
      {weeks.map((w, i) => (
        <Week
          key={w.week}
          label={fmt(i === 0 ? a.shop.thisWeek : a.shop.nextWeek, { week: w.week })}
          week={w.week}
          slots={slots}
          initial={w.items.map((x) => x.id)}
          items={items}
          onSaved={rotation.setData}
        />
      ))}
    </div>
  );
}

function Week({
  label,
  week,
  slots,
  initial,
  items,
  onSaved,
}: {
  label: string;
  week: string;
  slots: number;
  initial: number[];
  items: Item[];
  onSaved: (r: Rotation) => void;
}) {
  const a = useAdminDict();
  const d = useDict();
  const act = useAction();
  const [ids, setIds] = useState<number[]>(initial);
  const [pick, setPick] = useState("");
  const byId = new Map(items.map((i) => [i.id, i]));
  // Rotation sells shop items that are not permanent.
  const choices = items.filter((i) => i.active && i.source === "shop" && !i.permanent && !ids.includes(i.id));
  const changed = ids.join(",") !== initial.join(",");
  const name = (i: Item | undefined, id: number) => (i ? (d.lang === "ru" ? i.name_ru : i.name_uz) : `#${id}`);

  return (
    <section className={`panel ${s.box}`}>
      <div className={s.head}>
        <h2>{label}</h2>
        <span className={s.sub}>
          {ids.length} / {fmt(a.shop.slots, { n: slots })}
        </span>
      </div>
      {ids.length === 0 && <p className={s.muted}>{a.common.empty}</p>}
      <ol className={s.form}>
        {ids.map((id, n) => {
          const i = byId.get(id);
          return (
            <li key={id} className={s.row}>
              <span className={s.muted}>{n + 1}.</span>
              <span>{name(i, id)}</span>
              {i && <Badge tone={rarityTone[i.rarity]}>{a.shop.rarities[i.rarity] ?? i.rarity}</Badge>}
              <span className={s.mono}>{i?.key}</span>
              <button
                type="button"
                className={`btn btn-quiet ${s.small}`}
                disabled={n === 0}
                aria-label="↑"
                onClick={() => setIds((v) => [...v.slice(0, n - 1), v[n], v[n - 1], ...v.slice(n + 1)])}
              >
                ↑
              </button>
              <button
                type="button"
                className={`btn btn-quiet ${s.small}`}
                onClick={() => setIds((v) => v.filter((x) => x !== id))}
              >
                {a.common.remove}
              </button>
            </li>
          );
        })}
      </ol>
      {ids.length < slots && (
        <div className={s.toolbar}>
          <Field label={a.shop.pick}>
            <select value={pick} onChange={(e) => setPick(e.target.value)}>
              <option value="">—</option>
              {choices.map((i) => (
                <option key={i.id} value={i.id}>
                  {name(i, i.id)} · {i.slot} · {a.shop.rarities[i.rarity] ?? i.rarity}
                </option>
              ))}
            </select>
          </Field>
          <button
            type="button"
            className="btn btn-quiet"
            disabled={!pick}
            onClick={() => {
              setIds((v) => [...v, Number(pick)]);
              setPick("");
            }}
          >
            {a.shop.add}
          </button>
        </div>
      )}
      <ErrorBox error={act.error} />
      <div className={s.row}>
        <button
          type="button"
          className="btn"
          disabled={!changed || act.busy}
          onClick={async () => {
            const out = await act.call(() =>
              api<Rotation>(`/admin/rotation/${week}`, { method: "PUT", body: { item_ids: ids } }),
            );
            if (out) onSaved(out);
          }}
        >
          {a.common.save}
        </button>
        {act.done && !changed && <span className={s.ok}>{a.common.saved}</span>}
      </div>
    </section>
  );
}
