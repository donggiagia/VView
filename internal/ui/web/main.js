'use strict';
const $ = id => document.getElementById(id);
let st = {}, shown = false;

async function api(path, body) {
  const r = await fetch('api/' + path, { method: 'POST', body: JSON.stringify(body || {}) });
  const j = await r.json();
  if (!r.ok) throw new Error(j.error || 'Có lỗi, thử lại');
  return j;
}
const pretty = id => id ? id.replace(/(\d{3})(?=\d)/g, '$1 ') : '— — —';

function render() {
  $('id').textContent = pretty(st.id);
  $('pw').textContent = shown ? st.password : '••••••••';
  $('eye').textContent = shown ? 'Ẩn' : 'Hiện';
  $('eye').setAttribute('aria-pressed', shown);
  $('regen').hidden = st.isDefault;
  $('setpw').textContent = st.isDefault ? 'Đổi mật khẩu mặc định' : 'Đặt mật khẩu mặc định';
  $('clearpw').hidden = !st.isDefault;
  $('autostart').checked = st.autostart;
  $('restart').checked = st.restart;
  $('status').className = 'status ' + (st.online ? 'on' : 'off');
  $('status').lastElementChild.textContent = st.online ? 'Sẵn sàng kết nối'
    : st.server ? 'Đang nối tới máy chủ…' : 'Chưa có địa chỉ máy chủ';
  $('active').hidden = !st.active;
  $('activetext').textContent = 'Máy ' + pretty(st.active) + ' đang điều khiển máy này';
  $('version').textContent = 'Phiên bản ' + st.version;
  $('copyright').textContent = st.copyright;
  const known = (st.peers || []).join();
  if ($('known').dataset.v !== known) {
    $('known').dataset.v = known;
    $('known').replaceChildren(...(st.peers || []).map(p => new Option(pretty(p), pretty(p))));
  }
}
async function refresh() {
  try { st = await api('state'); render(); if (st.show) open(st.show); } catch { /* the app is restarting */ }
}
async function act(path, body) { st = await api(path, body); render(); }

function flash(b, text) {
  const old = b.textContent;
  b.textContent = text;
  setTimeout(() => { b.textContent = old; }, 1200);
}
$('copy').onclick = async () => {
  await api('copy', { text: 'ID: ' + pretty(st.id) + '\nMật khẩu: ' + st.password });
  flash($('copy'), 'Đã chép');
};
$('copy').title = 'Chép ID và mật khẩu để gửi cho người điều khiển';
$('eye').onclick = () => { shown = !shown; render(); };
$('regen').onclick = () => act('password', { action: 'regen' }).then(() => { shown = true; render(); });
$('kick').onclick = () => act('disconnect');
$('chat').onclick = () => api('chat');
$('hide').onclick = () => api('hide');
for (const k of ['autostart', 'restart']) {
  $(k).onchange = e => act('settings', { [k]: e.target.checked }).catch(err => { alertStatus(err.message); refresh(); });
}
function alertStatus(t) { $('status').lastElementChild.textContent = t; }

let putAway = false;
function open(which) {
  putAway = which === 'quit-only';
  const d = $({ quit: 'dquit', 'quit-only': 'dquit', about: 'dabout', server: 'dserver', password: 'dpw' }[which]);
  if (d.open) return;
  for (const o of document.querySelectorAll('dialog[open]')) o.close();
  const err = d.querySelector('.error');
  if (err) err.textContent = '';
  if (which === 'server') $('server').value = st.server || '';
  if (which === 'password') $('newpw').value = '';
  d.showModal();
}
$('quit').onclick = () => { putAway = false; api('quit').catch(() => {}); };
$('dquit').addEventListener('close', () => { if (putAway) api('hide'); putAway = false; });
$('about').onclick = () => open('about');
$('settings').onclick = () => open('server');
$('setpw').onclick = () => open('password');
for (const b of document.querySelectorAll('dialog [value=cancel]')) b.onclick = () => b.closest('dialog').close();
function submit(dialog, f) {
  dialog.querySelector('form').onsubmit = async e => {
    e.preventDefault();
    try { await f(); dialog.close(); } catch (x) { dialog.querySelector('.error').textContent = x.message; }
  };
}
submit($('dpw'), () => act('password', { action: 'set', value: $('newpw').value }));
submit($('dserver'), () => act('settings', { server: $('server').value }));
submit($('dabout'), async () => {});
$('clearpw').onclick = () => act('password', { action: 'clear' }).then(() => $('dpw').close());

$('target').oninput = e => {
  const d = e.target.value.replace(/\D/g, '').slice(0, 9);
  if (e.target.selectionStart === e.target.value.length) e.target.value = d ? pretty(d) : '';
  const saved = (st.peers || []).includes(d);
  $('tpw').placeholder = saved ? 'Đã nhớ' : '';
  $('remember').checked = saved || $('remember').checked;
};
$('connect').onsubmit = async e => {
  e.preventDefault();
  $('cerr').textContent = '';
  try {
    await api('connect', { id: $('target').value, password: $('tpw').value, remember: $('remember').checked });
    $('tpw').value = '';
  } catch (x) { $('cerr').textContent = x.message; }
};
for (const t of ['dragover', 'drop']) addEventListener(t, e => e.preventDefault());
document.addEventListener('contextmenu', e => { if (!e.target.closest('input,output')) e.preventDefault(); });
refresh();
setInterval(refresh, 1000);
