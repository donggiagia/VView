'use strict';
const $ = id => document.getElementById(id);
const canvas = $('screen'), ctx = canvas.getContext('2d', { alpha: false });
let live = false, block = false, weak = false, noteTimer = 0, can = new Set();

// The line to VView itself. All lines of a page are cut when this machine goes
// to sleep, so it is made again, and what was pressed meanwhile is sent then.
let ws;
const later = new Map();
function join() {
  ws = new WebSocket(location.href.replace(/^http/, 'ws').replace(/viewer\.html.*$/, 'ws/view'));
  ws.binaryType = 'arraybuffer';
  ws.onopen = () => { for (const o of later.values()) send(o); later.clear(); };
  ws.onmessage = hear;
  ws.onclose = () => {
    if (live) state({ s: 'retry', msg: 'Mất kết nối, đang nối lại…' });
    setTimeout(join, 300);
  };
}
const send = o => {
  if (ws.readyState === 1) ws.send(JSON.stringify(o));
  else if (['close', 'retry', 'wake', 'window'].includes(o.t)) later.set(o.t, o);
};
const input = e => { if (live) send({ t: 'in', e }); };

// Pictures are painted strictly in order: each one builds on the last.
let queue = Promise.resolve();
async function paint(buf) {
  const v = new DataView(buf), seq = v.getUint32(0), w = v.getUint16(4), h = v.getUint16(6);
  if (w > 16384 || h > 16384 || w * h > 1 << 27) throw new Error('picture too large');
  let p = 10;
  const jobs = [];
  for (let n = v.getUint16(8); n > 0; n--) {
    const x = v.getUint16(p), y = v.getUint16(p + 2), size = v.getUint32(p + 8);
    if (size === 4) { // was elsewhere in the picture until now
      jobs.push([null, x, y, v.getUint16(p + 12), v.getUint16(p + 14), v.getUint16(p + 4), v.getUint16(p + 6)]);
    } else {
      const type = v.getUint8(p + 12) === 0x89 ? 'image/png' : 'image/jpeg';
      jobs.push(createImageBitmap(new Blob([new Uint8Array(buf, p + 12, size)], { type })).then(b => [b, x, y]));
    }
    p += 12 + size;
  }
  const parts = await Promise.all(jobs);
  if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
  for (const [b, x, y, fx, fy, fw, fh] of parts) {
    if (!b) { ctx.drawImage(canvas, fx, fy, fw, fh, x, y, fw, fh); continue; }
    ctx.drawImage(b, x, y);
    b.close();
  }
  send({ t: 'ack', n: seq });
}

function hear(m) {
  if (typeof m.data !== 'string') {
    if (new DataView(m.data).getUint32(0) === 0xFFFFFFFF) return heard(m.data.slice(4));
    queue = queue.then(() => paint(m.data)).catch(oops);
    return;
  }
  const c = JSON.parse(m.data);
  switch (c.t) {
    case 'state': return state(c);
    case 'lang': return relabel(c.s);
    case 'mons': return monitors(c.mons || [], c.i || 0);
    case 'window': mode = c.s; return;
    case 'leave': return askLeave();
    case 'cursor': canvas.style.cursor = /^[a-z-]+$/.test(c.s) ? c.s : 'default'; return;
    case 'block': block = !!c.i; note(''); return;
    case 'weak': weak = !!c.i; note(''); return;
    case 'caps': can = new Set((c.s || '').split(' ')); return offer();
    case 'item': talk.item(c.item); arrived(c.item); return;
    case 'note': return note(tr(c.s), 5000);
    case 'audio': soundOn = false; showSound(); return note(tr(c.s), 6000);
    case 'sas': return note(tr(c.s), 6000);
    case 'reboot': return note(tr(c.s) || t('Máy kia sắp khởi động lại'), 8000);
    case 'refuse': return note(t('Windows chặn thao tác này: cửa sổ đang chạy quyền quản trị'), 4000);
  }
}

function note(text, ms) {
  clearTimeout(noteTimer);
  $('note').textContent = text || (weak ? t('Mạng chập chờn, đang tìm đường nối khác…')
    : block ? t('Máy kia đang ở màn hình khóa hoặc hộp thoại UAC') : '');
  if (ms) noteTimer = setTimeout(() => note(''), ms);
}
let said = {}, mons = [[], 0];
function relabel(code) {
  setLang(code);
  $('msg').textContent = tr(said.msg);
  name(...mons);
  showFull();
  showFit();
  showSound();
  offer();
  note('');
  talk.relabel();
}
let wakeTimer = 0;
function state(c) {
  said = c;
  if (c.peer) $('peer').textContent = c.peer;
  live = c.s === 'live';
  held.clear();
  if (!live && $('dleave').open) $('dleave').close();
  again = live && asked;
  if (live) { player?.port.postMessage('reset'); } else { can.clear(); }
  offer();
  $('veil').hidden = live;
  showTalk(!$('talk').hidden);
  $('msg').textContent = tr(c.msg);
  $('connect').hidden = c.s === 'connecting' || c.s === 'waking';
  // A machine that is awake answers before this button would show.
  clearTimeout(wakeTimer);
  $('wake').hidden = !c.wake || c.s === 'connecting';
  if (c.wake && c.s === 'connecting') wakeTimer = setTimeout(() => { $('wake').hidden = false; }, 4000);
  $('pw').hidden = !c.askpw;
  if (c.askpw) { $('pw').value = ''; $('pw').focus(); }
  if (live) { focused(document.hasFocus()); block = false; note(''); if (!$('talk').contains(document.activeElement)) canvas.focus(); }
}
function name(list, cur) {
  mons = [list, cur];
  const names = list.map((m, i) => (m.All ? (list.length === 3 ? t('Cả hai màn hình') : t('Tất cả màn hình')) : t('Màn hình {0}', i + 1))
    + ` (${m.W}×${m.H})`);
  $('mon').hidden = list.length < 2;
  $('mon').replaceChildren(...names.map((n, i) => new Option(n, i, false, i === cur)));
  $('which').hidden = list.length < 2;
  if (!$('dview').open || $('which').querySelectorAll('input').length !== list.length) {
    $('which').replaceChildren($('which').firstElementChild, ...names.map((n, i) => {
      const l = document.createElement('label'), r = document.createElement('input');
      l.className = 'check';
      r.type = 'radio'; r.name = 'mon'; r.value = i; r.checked = i === cur;
      l.append(r, ' ' + n + (list[i].Primary && list.length > 1 ? ', ' + t('chính') : ''));
      return l;
    }));
  }
}
function monitors(list, cur) {
  name(list, cur);
  if (!asked) ask();
  // The other side starts from its main monitor after a reconnection.
  else if (again) { if (chosen !== null && chosen !== cur && chosen < list.length) send({ t: 'mon', i: chosen }); }
  again = false;
}

// How to show the other machine: asked once, when the session starts.
let mode = 'normal', asked = false, again = false, chosen = null;
function ask() {
  asked = true;
  const d = window.devicePixelRatio;
  $('res').textContent = ` (${Math.round(screen.width * d)}×${Math.round(screen.height * d)})`;
  for (const r of document.getElementsByName('mode')) r.checked = r.value === mode;
  $('dview').showModal();
  $('dview').querySelector('.primary').focus();
}
$('dview').querySelector('form').onsubmit = () => {
  const m = document.querySelector('#which input:checked');
  if (m) pickMon(+m.value);
  setMode(document.querySelector('[name=mode]:checked').value, true);
};
$('dview').addEventListener('close', () => canvas.focus());
function pickMon(i) { chosen = i; send({ t: 'mon', i }); }
let before = 'normal';
function setMode(m, save) {
  if (m !== 'full') before = m;
  const full = m === 'full';
  document.body.classList.toggle('full', full);
  showFull();
  layBar();
  send({ t: 'window', s: m, i: save ? 1 : 0 });
}
function showFull() {
  const full = document.body.classList.contains('full');
  $('full').setAttribute('aria-pressed', full);
  $('full').textContent = full ? t('Thoát toàn màn hình') : t('Toàn màn hình');
}
$('full').onclick = () => { setMode(document.body.classList.contains('full') ? before : 'full'); canvas.focus(); };
// The toolbar can be put away, leaving a tab at the top edge. Full screen
// always starts that way, and there the bar comes down over the picture.
let slim = false;
function layBar(down = false) {
  const away = slim || document.body.classList.contains('full');
  document.body.classList.toggle('slim', away);
  $('pull').hidden = !away || down;
  $('bar').classList.toggle('down', down);
}
$('slim').onclick = () => { if (!document.body.classList.contains('full')) slim = true; layBar(); canvas.focus(); };
$('min').onclick = () => { layBar(); send({ t: 'window', s: 'min' }); };
$('pull').onclick = () => { slim = false; layBar(document.body.classList.contains('full')); canvas.focus(); };
$('stage').addEventListener('pointerdown', () => { if ($('bar').classList.contains('down')) layBar(); });
$('again').onsubmit = e => { e.preventDefault(); send({ t: 'retry', s: $('pw').hidden ? '' : $('pw').value }); };
$('wake').onclick = () => { $('wake').hidden = true; send({ t: 'wake' }); };
const leave = () => send({ t: 'close' });
function askLeave() {
  if (!live) return leave();
  for (const d of document.querySelectorAll('dialog[open]')) d.close();
  $('dleave').showModal();
}
$('close').onclick = $('leave').onclick = leave;
$('stop').onclick = askLeave;
$('dleave').addEventListener('close', () => { send({ t: 'stay' }); canvas.focus(); });
$('mon').onchange = e => { pickMon(+e.target.value); canvas.focus(); };
$('fit').onclick = () => {
  $('stage').classList.toggle('fit');
  showFit();
  canvas.focus();
};
function showFit() {
  const on = $('stage').classList.contains('fit');
  $('fit').textContent = on ? t('Vừa khung') : t('Kích thước thật');
  $('fit').setAttribute('aria-pressed', on);
}
$('combo').onchange = e => {
  const pick = e.target.value, keys = pick.split(' ').filter(Boolean);
  e.target.value = '';
  if (pick === '!sas') { send({ t: 'sas' }); canvas.focus(); return; }
  if (pick === '!reboot') { $('force').checked = false; $('dreboot').showModal(); return; }
  for (const c of keys) input({ t: 'k', c, d: true });
  for (const c of keys.reverse()) input({ t: 'k', c });
  canvas.focus();
};

// What an older VView on the other side cannot do stays switched off.
function offer() {
  const old = live ? t('Máy kia cần VView bản mới hơn') : '';
  $('reboot').disabled = !can.has('reboot');
  $('sas').disabled = !can.has('sas');
  $('sas').title = can.has('sas') || !live ? '' : t('Trên máy kia, bấm Màn hình khóa rồi cài dịch vụ thì mới dùng được phím này');
  $('sound').disabled = !can.has('audio');
  $('file').disabled = !can.has('file');
  $('sound').title = can.has('audio') ? t('Nghe âm thanh đang phát trên máy kia') : old;
  $('file').title = can.has('file') ? t('Có thể kéo thả file vào cửa sổ này') : old;
  talk.enable(can.has('chat'));
  if (can.has('audio') && soundOn) send({ t: 'audio', i: 1 }); // after a reconnection
}
for (const b of document.querySelectorAll('dialog [value=cancel]')) b.onclick = () => b.closest('dialog').close();
$('dreboot').querySelector('form').onsubmit = () => send({ t: 'reboot', i: $('force').checked ? 1 : 0 });

// Chat and files
const talk = setupTalk({
  root: $('talk'), note: text => note(text, 5000),
  say: s => send({ t: 'chat', s }),
  cancel: n => send({ t: 'cancel', n }),
  folder: n => send({ t: 'folder', n }),
  close: () => toggleTalk(false),
});
// The panel lies over the picture and can be put away, leaving a tab at the
// right edge. Once put away by hand it stays there and only counts.
let tucked = false, unread = 0;
const seen = new Set();
function showTalk(on) {
  const opened = on && $('talk').hidden;
  $('talk').hidden = !on;
  if (opened) talk.latest(); // nothing scrolls while hidden
  $('chat').setAttribute('aria-pressed', on);
  if (on) { tucked = false; unread = 0; }
  $('tab').hidden = on || !live;
  $('unread').hidden = !unread;
  $('unread').textContent = unread;
}
function arrived(it) {
  // About a file there is a question first, and a refused one is no news.
  if (it.mine || seen.has(it.id) || (it.state && it.state !== 'run' && it.state !== 'ok')) return;
  seen.add(it.id);
  if (!$('talk').hidden) return;
  if (tucked) unread++;
  showTalk(!tucked);
}
function toggleTalk(on) { tucked = !on; showTalk(on); if (on) talk.focus(); else canvas.focus(); }
$('tuck').onclick = () => toggleTalk(false);
$('tab').onclick = () => toggleTalk(true);
$('chat').onclick = () => toggleTalk($('talk').hidden);
$('file').onclick = () => { showTalk(true); $('talk').querySelector('input[type=file]').click(); };

// Sound
let soundOn = false, player = null;
function showSound() {
  $('sound').textContent = soundOn ? t('Âm thanh: bật') : t('Âm thanh: tắt');
  $('sound').setAttribute('aria-pressed', soundOn);
}
$('sound').onclick = async () => {
  soundOn = !soundOn;
  showSound();
  if (soundOn && !player) {
    try {
      const a = new AudioContext({ sampleRate: 48000, latencyHint: 'interactive' });
      await a.audioWorklet.addModule('sound.js');
      player = new AudioWorkletNode(a, 'sound', { numberOfInputs: 0, outputChannelCount: [2] });
      player.connect(a.destination);
    } catch (e) {
      oops(e);
      soundOn = false;
      showSound();
      return note(t('Máy này không phát được âm thanh'), 5000);
    }
  }
  player?.port.postMessage('reset');
  send({ t: 'audio', i: soundOn ? 1 : 0 });
  canvas.focus();
};
function heard(buf) { if (soundOn) player?.port.postMessage(buf, [buf]); }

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
  // How far WebKitGTK scrolls depends on the window, so go by its notches.
  const by = (d, w) => GTK && w && w % 120 === 0 ? Math.sign(d) * Math.abs(w) : Math.round(d * k);
  input({ t: 'w', dx: by(e.deltaX, e.wheelDeltaX), dy: by(e.deltaY, e.wheelDeltaY) });
}, { passive: false });
addEventListener('contextmenu', e => { if (!e.target.closest('.talk')) e.preventDefault(); });

// Keyboard
const held = new Set();
const typing = e => !live || (e.target !== canvas && e.target !== document.body);
addEventListener('keydown', e => {
  if (e.key === 'F1' && !e.ctrlKey && !e.altKey && !e.shiftKey) {
    e.preventDefault();
    if (!e.repeat && live) toggleTalk($('talk').hidden || !$('talk').contains(document.activeElement));
    return;
  }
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
const focused = on => send({ t: 'focus', i: on ? 1 : 0 });
addEventListener('focus', () => focused(true));
addEventListener('blur', () => {
  focused(false);
  if (live) send({ t: 'rel' });
  held.clear();
});

join();
