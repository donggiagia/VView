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
let who = '';
async function refresh() {
  try {
    const s = await api('talk', { v });
    if (s.v === v) return;
    v = s.v;
    if (s.lang !== lang) { setLang(s.lang); talk.clear(); }
    if (s.with !== who) { talk.clear(); who = s.with; }
    for (const it of s.items) talk.item(it);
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
