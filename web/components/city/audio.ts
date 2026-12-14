// The City's music and sounds, synthesised with Web Audio: a slow synthwave
// loop (pad chords, an arpeggio, a soft bass) and a door chime. No files.

const BPM = 92;
const STEP = 60 / BPM / 4; // sixteenth notes
// Am - F - C - G, one bar each.
const CHORDS = [
  [57, 60, 64],
  [53, 57, 60],
  [48, 52, 55],
  [55, 59, 62],
];
const ARP = [0, 1, 2, 1, 0, 2, 1, 2];

const hz = (midi: number) => 440 * 2 ** ((midi - 69) / 12);

export class CityAudio {
  private ctx: AudioContext | null = null;
  private master: GainNode | null = null;
  private delay: DelayNode | null = null;
  private timer: ReturnType<typeof setInterval> | null = null;
  private step = 0;
  private next = 0;
  playing = false;

  private ensure(): AudioContext | null {
    if (this.ctx) return this.ctx;
    const Ctor =
      window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!Ctor) return null;
    const ctx = new Ctor();
    const master = ctx.createGain();
    master.gain.value = 0.16;
    master.connect(ctx.destination);
    const delay = ctx.createDelay(1);
    delay.delayTime.value = STEP * 3;
    const feedback = ctx.createGain();
    feedback.gain.value = 0.32;
    delay.connect(feedback).connect(delay);
    delay.connect(master);
    this.ctx = ctx;
    this.master = master;
    this.delay = delay;
    return ctx;
  }

  private tone(
    freq: number,
    at: number,
    len: number,
    type: OscillatorType,
    gain: number,
    cutoff: number,
    echo = false,
  ) {
    const ctx = this.ctx!;
    const osc = ctx.createOscillator();
    osc.type = type;
    osc.frequency.value = freq;
    const filter = ctx.createBiquadFilter();
    filter.type = "lowpass";
    filter.frequency.value = cutoff;
    const env = ctx.createGain();
    env.gain.setValueAtTime(0, at);
    env.gain.linearRampToValueAtTime(gain, at + Math.min(0.08, len / 3));
    env.gain.exponentialRampToValueAtTime(0.0001, at + len);
    osc.connect(filter).connect(env).connect(this.master!);
    if (echo) env.connect(this.delay!);
    osc.start(at);
    osc.stop(at + len + 0.05);
  }

  private schedule() {
    const ctx = this.ctx!;
    while (this.next < ctx.currentTime + 0.15) {
      const bar = Math.floor(this.step / 16) % CHORDS.length;
      const chord = CHORDS[bar];
      const s = this.step % 16;
      if (s === 0) {
        for (const n of chord) this.tone(hz(n), this.next, STEP * 16, "sawtooth", 0.05, 900);
      }
      if (s % 4 === 0) this.tone(hz(chord[0] - 24), this.next, STEP * 3, "triangle", 0.22, 400);
      if (s % 2 === 0) {
        const n = chord[ARP[(s / 2) % ARP.length]] + 12;
        this.tone(hz(n), this.next, STEP * 1.6, "square", 0.035, 2400, true);
      }
      this.next += STEP;
      this.step++;
    }
  }

  start() {
    const ctx = this.ensure();
    if (!ctx || this.playing) return;
    void ctx.resume();
    this.playing = true;
    this.next = ctx.currentTime + 0.05;
    this.timer = setInterval(() => this.schedule(), 40);
  }

  stop() {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
    this.playing = false;
  }

  /** A two-note chime when a door opens; plays even with the music off. */
  chime() {
    const ctx = this.ensure();
    if (!ctx) return;
    void ctx.resume();
    const t = ctx.currentTime + 0.01;
    this.tone(hz(76), t, 0.35, "sine", 0.25, 4000);
    this.tone(hz(83), t + 0.12, 0.5, "sine", 0.22, 4000);
  }

  close() {
    this.stop();
    void this.ctx?.close();
    this.ctx = null;
  }
}
