import styles from "./page.module.css";

// Placeholder until phase 1: shows the neon look and the HUD pieces
// (energy, Neon, Crystals, Hunter rank) that every page will carry.
export default function Home() {
  return (
    <main className={styles.scene}>
      <div className={styles.skyline} aria-hidden />
      <section className={styles.card}>
        <h1 className={styles.title}>TENSEI</h1>
        <p className={styles.tag}>
          Anime tomosha qiling, kvestlarni bajaring, neon shaharda darajangizni oshiring.
        </p>
        <div className={styles.hud} aria-label="O'yin paneli namunasi">
          <span className={styles.energy}>
            ⚡ 8/8 <span className={styles.bar} aria-hidden />
          </span>
          <span className={styles.chip}>◆ 0 Neon</span>
          <span className={styles.chip}>💎 0</span>
          <span className={styles.chip}>Rank E · Lv 1</span>
        </div>
        <p className={styles.soon}>Shahar tez orada ochiladi</p>
      </section>
    </main>
  );
}
