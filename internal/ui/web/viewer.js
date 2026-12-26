'use strict';
const $ = id => document.getElementById(id);
const canvas = $('screen'), ctx = canvas.getContext('2d', { alpha: false });
const ws = new WebSocket(location.href.replace(/^http/, 'ws').replace(/viewer\.html.*$/, 'ws/view'));
ws.binaryType = 'arraybuffer';
let live = false, block = false, noteTimer = 0;

const send = o => { if (ws.readyState === 1) ws.send(JSON.stringify(o)); };
const input = e => { if (live) send({ t: 'in', e }); };

// Pictures are painted strictly in order: each one builds on the last.
let queue = Promise.resolve();
async function paint(buf) {
  const v = new DataView(buf), seq = v.getUint32(0), w = v.getUint16(4), h = v.getUint16(6);
  let p = 10;
  const jobs = [];
  for (let n = v.getUint16(8); n > 0; n--) {
    const x = v.getUint16(p), y = v.getUint16(p + 2), size = v.getUint32(p + 8);
    jobs.push(createImageBitmap(new Blob([new Uint8Array(buf, p + 12, size)], { type: 'image/jpeg' })).then(b => [b, x, y]));
    p += 12 + size;
  }
  const parts = await Promise.all(jobs);
  if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
  for (const [b, x, y] of parts) { ctx.drawImage(b, x, y); b.close(); }
  send({ t: 'ack', n: seq });
}

ws.onmessage = m => {
  if (typeof m.data !== 'string') {
    queue = queue.then(() => paint(m.data)).catch(e => console.error(e));
    return;
  }
  const c = JSON.parse(m.data);
  switch (c.t) {
    case 'state': return state(c);
    case 'mons': return monitors(c.mons || [], c.i || 0);
    case 'cursor': canvas.style.cursor = c.s || 'default'; return;
    case 'block': block = !!c.i; note(''); return;
    case 'refuse': return note('Windows chặn thao tác này: cửa sổ đang chạy quyền quản trị', 4000);
  }
};
ws.onclose = () => state({ s: 'ended', msg: 'Phiên đã kết thúc' });

function note(text, ms) {
  clearTimeout(noteTimer);
  $('note').textContent = text || (block ? 'Máy kia đang ở màn hình khóa hoặc hộp thoại UAC' : '');
  if (ms) noteTimer = setTimeout(() => note(''), ms);
}
function state(c) {
  if (c.peer) $('peer').textContent = c.peer;
  live = c.s === 'live';
  held.clear();
  $('veil').hidden = live;
  $('msg').textContent = c.msg || '';
  const stopped = c.s === 'error' || c.s === 'ended';
  $('choices').hidden = !stopped || ws.readyState !== 1;
  $('pw').hidden = !c.askpw;
  if (c.askpw) { $('pw').value = ''; $('pw').focus(); }
  if (live) { block = false; note(''); canvas.focus(); }
}
function monitors(list, cur) {
  $('mon').hidden = list.length < 2;
  $('mon').replaceChildren(...list.map((m, i) => new Option(`Màn hình ${i + 1} (${m.W}×${m.H})`, i, false, i === cur)));
}
$('again').onsubmit = e => { e.preventDefault(); send({ t: 'retry', s: $('pw').hidden ? '' : $('pw').value }); };
$('close').onclick = $('stop').onclick = () => send({ t: 'close' });
$('mon').onchange = e => { send({ t: 'mon', i: +e.target.value }); canvas.focus(); };
$('fit').onclick = () => {
  const on = $('stage').classList.toggle('fit');
  $('fit').textContent = on ? 'Vừa khung' : 'Kích thước thật';
  $('fit').setAttribute('aria-pressed', on);
  canvas.focus();
};
$('combo').onchange = e => {
  const keys = e.target.value.split(' ').filter(Boolean);
  e.target.value = '';
  for (const c of keys) input({ t: 'k', c, d: true });
  for (const c of keys.reverse()) input({ t: 'k', c });
  canvas.focus();
};

// Mouse
const at = e => {
  const r = canvas.getBoundingClientRect();
  return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height };
};
let moved = null;
canvas.onpointermove = e => {
  if (!moved) requestAnimationFrame(() => { if (moved) input({ t: 'm', ...moved }); moved = null; });
  moved = at(e);
};
// No preventDefault here: it would suppress the mousedown handled below.
canvas.onpointerdown = e => {
  canvas.focus();
  canvas.setPointerCapture(e.pointerId);
};
canvas.addEventListener('mousedown', e => { e.preventDefault(); moved = null; held.add('b' + e.button); input({ t: 'b', b: e.button, d: true, ...at(e) }); });
addEventListener('mouseup', e => {
  if (!held.delete('b' + e.button)) return;
  e.preventDefault(); moved = null; input({ t: 'b', b: e.button, ...at(e) });
});
canvas.addEventListener('wheel', e => {
  if (!live) return;
  e.preventDefault();
  const k = e.deltaMode === 1 ? 40 : e.deltaMode === 2 ? 800 : 1.2;
  input({ t: 'w', dx: Math.round(e.deltaX * k), dy: Math.round(e.deltaY * k) });
}, { passive: false });
addEventListener('contextmenu', e => e.preventDefault());

// Keyboard
const held = new Set();
const typing = e => !live || (e.target !== canvas && e.target !== document.body);
addEventListener('keydown', e => {
  if (typing(e)) return;
  e.preventDefault();
  let c = e.code;
  if (!c || c === 'Unidentified') {
    // Composed by an input method such as Unikey: no physical key.
    if ([...e.key].length === 1) return input({ t: 't', s: e.key });
    c = e.key; // Backspace and friends
  }
  held.add(c);
  input({ t: 'k', c, d: true });
});
addEventListener('keyup', e => {
  const c = e.code && e.code !== 'Unidentified' ? e.code : e.key;
  // Windows reports only the release of Print Screen.
  if (c === 'PrintScreen' && !held.has(c) && !typing(e)) input({ t: 'k', c, d: true });
  else if (!held.delete(c)) return;
  e.preventDefault();
  input({ t: 'k', c });
});
addEventListener('blur', () => {
  if (live) send({ t: 'rel' });
  held.clear();
});
