'use strict';
const $ = id => document.getElementById(id);
let v = -1, timer = 0;

async function api(path, body) {
  const r = await fetch('api/' + path, { method: 'POST', body: JSON.stringify(body || {}) });
  const j = await r.json();
  if (!r.ok) throw new Error(tr(j.error) || t('Có lỗi, thử lại'));
  return j;
}
function note(text) {
  clearTimeout(timer);
  $('note').textContent = text;
  timer = setTimeout(() => { $('note').textContent = ''; }, 5000);
}
const tell = (path, body) => api(path, body).catch(e => note(e.message));
const talk = setupTalk({
  root: $('talk'), note,
  say: text => tell('say', { text }).then(refresh),
  cancel: id => tell('cancel', { id }),
  folder: id => tell('folder', { id }),
});
// VView makes this window a narrow tab at the edge of the screen; the page
// goes by its width.
const small = matchMedia('(max-width: 80px)'), seen = new Set();
let unread = 0, mine = false;
function count(n) {
  unread = n;
  $('unread').hidden = !n;
  $('unread').textContent = n;
}
small.onchange = () => {
  if (small.matches) return;
  count(0);
  talk.latest();
  if (mine) talk.focus(); // opened here, not by VView
  mine = false;
};
$('tuck').onclick = () => tell('tuck', { away: true });
$('tab').onclick = () => { mine = true; tell('tuck', { away: false }); };
let who = '';
async function refresh() {
  try {
    const s = await api('talk', { v });
    if (s.v === v) return;
    v = s.v;
    if (s.lang !== lang) { setLang(s.lang); talk.clear(); }
    if (s.with !== who) { talk.clear(); who = s.with; }
    for (const it of s.items) {
      talk.item(it);
      if (it.mine || seen.has(it.id) || (it.state && it.state !== 'run' && it.state !== 'ok')) continue;
      seen.add(it.id);
      if (small.matches) count(unread + 1);
    }
    talk.enable(s.active);
    $('kick').hidden = !s.active;
    $('with').textContent = s.active ? t('Máy {0} đang điều khiển máy này', s.with) : t('Phiên điều khiển đã kết thúc');
  } catch { /* the app is restarting */ }
}
$('kick').onclick = () => tell('disconnect').then(refresh);
document.addEventListener('contextmenu', e => { if (!e.target.closest('textarea,li')) e.preventDefault(); });
addEventListener('keydown', e => { if (e.key === 'F1') { e.preventDefault(); talk.focus(); } });
refresh().then(() => talk.focus());
setInterval(refresh, 400);
