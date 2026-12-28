'use strict';
// Tries what the other pages need, for "vview --check".
const lines = [];
async function step(name, f) {
  const from = performance.now();
  let r;
  try { r = await Promise.race([f(), new Promise((_, no) => setTimeout(() => no(new Error('no answer')), 4000))]); } catch (e) { r = 'FAILED: ' + e; }
  lines.push(`${name}: ${r ?? 'ok'} (${Math.round(performance.now() - from)} ms)`);
}
(async () => {
  lines.push('browser: ' + navigator.userAgent, `size: ${innerWidth}x${innerHeight} at ${devicePixelRatio}`);
  const c = document.getElementById('c'), g = c.getContext('2d');
  await step('pictures', async () => {
    g.fillStyle = '#c04020';
    g.fillRect(0, 0, 64, 64);
    for (const type of ['image/png', 'image/jpeg']) {
      const blob = await new Promise(f => c.toBlob(f, type)), b = await createImageBitmap(blob);
      g.clearRect(0, 0, 64, 64);
      g.drawImage(b, 0, 0);
      const p = g.getImageData(30, 30, 1, 1).data;
      if (Math.abs(p[0] - 0xc0) + Math.abs(p[1] - 0x40) + Math.abs(p[2] - 0x20) > 24) throw new Error(type + ' came out as ' + p);
    }
  });
  await step('socket', () => new Promise((ok, no) => {
    const w = new WebSocket(location.href.replace(/^http/, 'ws').replace(/[^/]*$/, 'ws/check'));
    w.binaryType = 'arraybuffer';
    w.onmessage = m => { w.close(); m.data.byteLength === 5 ? ok() : no(new Error('odd answer')); };
    w.onerror = () => no(new Error('no connection'));
  }));
  await step('sound', async () => {
    const a = new AudioContext({ sampleRate: 48000 }), was = [a.state];
    a.onstatechange = () => was.push(a.state);
    a.resume().then(() => was.push('resumed'), e => was.push('refused ' + e));
    await a.audioWorklet.addModule('sound.js');
    new AudioWorkletNode(a, 'sound', { numberOfInputs: 0, outputChannelCount: [2] }).connect(a.destination);
    for (let i = 0; i < 30 && !(a.currentTime > 0); i++) await new Promise(f => setTimeout(f, 100));
    if (!(a.currentTime > 0)) throw new Error('does not start: ' + was.join(', '));
    return was.join(', ');
  });
  await step('dialog', async () => {
    const d = document.body.appendChild(document.createElement('dialog'));
    d.showModal();
    d.close();
  });
  await fetch('api/checked', { method: 'POST', body: JSON.stringify({ lines }) });
})();
