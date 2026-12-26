'use strict';
// Plays the packets made by internal/audio. A short reserve hides uneven
// arrival; when too much has gathered, some is skipped to stay near live.
const START = 5, MOST = 20; // packets of 20 ms
const STEPS = [7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88, 97,
  107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876, 963,
  1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894, 6484,
  7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767];
const TURNS = [-1, -1, -1, -1, 2, 4, 6, 8];

function decode(buf) {
  const d = new DataView(buf), n = buf.byteLength - 12, out = [new Float32Array(n), new Float32Array(n)];
  for (let c = 0; c < 2; c++) {
    let at = d.getInt16(4 + 4 * c), step = Math.min(d.getUint8(6 + 4 * c), 88);
    for (let i = 0; i < n; i++) {
      const code = (d.getUint8(12 + i) >> (4 * c)) & 15, s = STEPS[step];
      let v = s >> 3;
      if (code & 4) v += s;
      if (code & 2) v += s >> 1;
      if (code & 1) v += s >> 2;
      at = Math.max(-32768, Math.min(32767, code & 8 ? at - v : at + v));
      step = Math.max(0, Math.min(88, step + TURNS[code & 7]));
      out[c][i] = at / 32768;
    }
  }
  return out;
}

registerProcessor('sound', class extends AudioWorkletProcessor {
  constructor() {
    super();
    this.reset();
    this.port.onmessage = m => {
      if (m.data === 'reset') return this.reset();
      if (m.data === 'peak') { this.port.postMessage(this.peak); this.peak = 0; return; }
      const seq = new DataView(m.data).getUint32(0);
      if (seq <= this.last) return; // too late
      this.last = seq;
      this.q.push(decode(m.data));
      if (this.q.length > MOST) this.q.splice(0, this.q.length - START);
    };
  }
  reset() { this.q = []; this.off = 0; this.last = 0; this.going = false; this.peak = 0; }
  process(_, [out]) {
    if (!this.going && this.q.length >= START) this.going = true;
    for (let i = 0; this.going && i < out[0].length; i++) {
      const p = this.q[0];
      if (!p) { this.going = false; break; }
      for (let c = 0; c < out.length; c++) out[c][i] = p[c % 2][this.off];
      this.peak = Math.max(this.peak, Math.abs(p[0][this.off]));
      if (++this.off >= p[0].length) { this.off = 0; this.q.shift(); }
    }
    return true;
  }
});
