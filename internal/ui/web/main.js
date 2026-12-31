'use strict';
const $ = id => document.getElementById(id);
let st = {}, shown = false;

async function api(path, body) {
  const r = await fetch('api/' + path, { method: 'POST', body: JSON.stringify(body || {}) });
  const j = await r.json();
  if (!r.ok) throw new Error(tr(j.error) || t('Có lỗi, thử lại'));
  return j;
}
const pretty = id => id ? id.replace(/(\d{3})(?=\d)/g, '$1 ') : '— — —';

function render() {
  document.body.dataset.os = st.os;
  if (st.lang !== lang) setLang(st.lang);
  $('lang').value = lang;
  $('id').textContent = pretty(st.id);
  $('pw').textContent = shown ? st.password : '••••••••';
  $('eye').textContent = shown ? t('Ẩn') : t('Hiện');
  $('eye').setAttribute('aria-pressed', shown);
  $('regen').hidden = st.isDefault;
  $('setpw').textContent = st.isDefault ? t('Đổi mật khẩu mặc định') : t('Đặt mật khẩu mặc định');
  $('clearpw').hidden = !st.isDefault;
  $('autostart').checked = st.autostart;
  $('restart').checked = st.restart;
  $('status').className = 'status ' + (st.online ? 'on' : 'off');
  $('status').lastElementChild.textContent = st.online ? t('Sẵn sàng kết nối')
    : st.server ? t('Đang nối tới máy chủ…') : t('Chưa có địa chỉ máy chủ');
  $('active').hidden = !st.active;
  $('activetext').textContent = st.who ? t('{1} (máy {0}) đang điều khiển máy này', pretty(st.active), st.who)
    : t('Máy {0} đang điều khiển máy này', pretty(st.active));
  renderAccount();
  renderService();
  $('version').textContent = t('Phiên bản {0}', st.version);
  $('copyright').textContent = st.copyright;
  if (!$('sites').firstChild) $('sites').append(...st.sites.flatMap((name, n) => {
    const b = Object.assign(document.createElement('button'), { type: 'button', className: 'link', textContent: name });
    b.onclick = () => api('site', { n });
    return n ? [' | ', b] : [b];
  }));
  showSaved();
}
async function refresh() {
  try { st = await api('state'); render(); if (st.show) open(st.show); } catch { /* the app is restarting */ }
}
async function act(path, body) { st = await api(path, body); render(); }

function flash(b, text) {
  b.textContent = text;
  setTimeout(() => { b.textContent = t('Chép'); }, 1200);
}
$('copy').onclick = async () => {
  await api('copy', { text: 'ID: ' + pretty(st.id) + '\n' + t('Mật khẩu') + ': ' + st.password });
  flash($('copy'), t('Đã chép'));
};
$('eye').onclick = () => { shown = !shown; render(); };
$('regen').onclick = () => act('password', { action: 'regen' }).then(() => { shown = true; render(); });
$('kick').onclick = () => act('disconnect');
$('chat').onclick = () => api('chat');
$('hide').onclick = () => api('hide');
for (const k of ['autostart', 'restart']) {
  $(k).onchange = e => act('settings', { [k]: e.target.checked }).catch(err => { alertStatus(err.message); refresh(); });
}
function alertStatus(text) { $('status').lastElementChild.textContent = text; }
$('lang').replaceChildren(...LANGS.map(([code, name]) => new Option(name, code)));
for (const o of $('lang').options) o.lang = o.value;
$('lang').onchange = e => act('settings', { lang: e.target.value }).catch(err => alertStatus(err.message));

let putAway = false;
function open(which) {
  putAway = which === 'quit-only';
  const d = $({ quit: 'dquit', 'quit-only': 'dquit', about: 'dabout', server: 'dserver', password: 'dpw', sign: 'dsign', secure: 'dsecure', wake: 'dwake' }[which]);
  if (d.open) return;
  for (const o of document.querySelectorAll('dialog[open]')) o.close();
  const err = d.querySelector('.error');
  if (err) err.textContent = '';
  if (which === 'server') {
    $('server').value = ''; // the address in use is not shown
    $('which').textContent = { vview: t('Đang dùng máy chủ của VView.'), own: t('Đang dùng máy chủ riêng.') }[st.server] || t('Chưa có địa chỉ máy chủ');
  }
  if (which === 'password') $('newpw').value = '';
  if (which === 'about') $('logged').hidden = true;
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
$('savelog').onclick = async () => {
  $('savelog').disabled = true;
  try { $('logged').textContent = t('Đã lưu tệp {0}', (await api('report')).name); } catch (x) { $('logged').textContent = x.message; }
  $('logged').hidden = false;
  $('savelog').disabled = false;
};

// The Windows service for the sign-in, lock and UAC screens
let busy = false;
function renderService() {
  const s = st.service, fine = s.linked && !s.old;
  $('svc').className = 'status ' + (fine ? 'on' : s.installed ? 'off' : '');
  $('svc').lastElementChild.textContent = busy ? t('Đang chờ Windows…')
    : fine ? t('Dịch vụ đang chạy')
      : s.old ? t('Dịch vụ thuộc bản VView khác. Bấm Cài lại để cập nhật')
        : s.linked === false && s.running ? t('Dịch vụ đang chạy cho người dùng khác của máy này')
          : s.installed ? t('Dịch vụ đã cài nhưng không chạy') : t('Chưa cài dịch vụ');
  $('svcon').textContent = s.installed ? t('Cài lại') : t('Cài dịch vụ');
  $('svcoff').hidden = !s.installed;
  $('svcon').disabled = $('svcoff').disabled = busy;
}
async function service(install) {
  const err = $('dsecure').querySelector('.error');
  err.textContent = '';
  busy = true;
  renderService();
  try { st = await api('service', { install }); } catch (x) { err.textContent = x.message; }
  busy = false;
  render();
}
$('secure').onclick = () => open('secure');
$('svcoff').onclick = () => service(false);
$('dsecure').querySelector('form').onsubmit = e => { e.preventDefault(); service(true); };

// Being woken by a phone nearby
async function waking(on) {
  const err = $('dwake').querySelector('.error');
  err.textContent = '';
  $('wakeon').disabled = $('wakeoff').disabled = true;
  try { showWaking(await api('wake', { on })); } catch (x) { err.textContent = x.message; }
  $('wakeon').disabled = $('wakeoff').disabled = false;
}
function showWaking(w) {
  $('w-off').hidden = $('wakeon').hidden = w.on;
  $('w-on').hidden = $('wakeoff').hidden = !w.on;
  $('qr').src = w.qr || 'data:,';
  $('wnote').textContent = w.note ? tr(w.note) : '';
}
$('wake').onclick = () => { showWaking({ on: st.wake }); open('wake'); waking(); };
$('dwake').addEventListener('close', () => { $('qr').src = 'data:,'; });
$('wakeoff').onclick = () => waking(false);
$('dwake').querySelector('form').onsubmit = e => { e.preventDefault(); waking(true); };

// Signing in. Once it is done the connection asked for goes ahead.
let after = false;
function renderAccount() {
  const a = st.account, d = $('dsign');
  $('who').hidden = !a.methods?.length;
  $('who').textContent = a.email || t('Đăng nhập');
  const step = a.email ? 'in' : a.step || 'pick';
  for (const s of ['pick', 'code', 'browser', 'in']) $('s-' + s).hidden = s !== step;
  for (const how of ['google', 'microsoft']) $(how).hidden = !a.methods?.includes(how);
  $('bymail').hidden = !a.methods?.includes('email');
  $('codeto').textContent = t('Mã 6 chữ số đã gửi tới {0}. Nếu không thấy, xem trong thư rác.', a.to);
  $('signedas').textContent = t('Bạn đang đăng nhập bằng {0}', a.email);
  $('signout').hidden = step !== 'in';
  $('other').hidden = step !== 'code' && step !== 'browser';
  if (d.open && a.err) d.querySelector('.error').textContent = tr(a.err);
  if (a.email && after && d.open) {
    after = false;
    d.close();
    $('connect').requestSubmit();
  }
}
let asking = false;
async function sign(path, body) {
  const err = $('dsign').querySelector('.error');
  if (asking) return;
  asking = true;
  err.textContent = '';
  for (const b of $('dsign').querySelectorAll('button')) b.disabled = true;
  try { await act(path, body); } catch (x) { err.textContent = x.message; }
  for (const b of $('dsign').querySelectorAll('button')) b.disabled = false;
  asking = false;
  if (st.account.step === 'code') $('code').focus();
}
$('who').onclick = () => { after = false; open('sign'); };
$('google').onclick = () => sign('signin', { how: 'google' });
$('microsoft').onclick = () => sign('signin', { how: 'microsoft' });
$('other').onclick = () => sign('signin-cancel');
$('signout').onclick = () => sign('signout');
$('dsign').querySelector('form').onsubmit = e => {
  e.preventDefault();
  if (st.account.step === 'code') sign('code', { code: $('code').value }).then(() => { $('code').value = ''; });
  else if (!st.account.email && !st.account.step && $('email').value.trim()) sign('signin', { how: 'email', email: $('email').value });
};
$('dsign').addEventListener('close', () => { if (st.account.step === 'browser') api('signin-cancel'); });
$('clearpw').onclick = () => act('password', { action: 'clear' }).then(() => $('dpw').close());

$('target').oninput = e => {
  const d = e.target.value.replace(/\D/g, '').slice(0, 9);
  if (e.target.selectionStart === e.target.value.length) e.target.value = d ? pretty(d) : '';
  showSaved();
  list(true);
};

// Machines connected to before. Their passwords never reach this page: the
// app fills one in when the box is left empty.
let at = -1;
const typed = () => $('target').value.replace(/\D/g, '');
function showSaved() {
  const saved = (st.peers || []).includes(typed());
  $('tpw').placeholder = saved ? '••••••••' : '';
  $('tpw').title = saved ? t('Đã nhớ') : '';
}
const matches = () => (st.peers || []).filter(p => typed().length === 9 || p.startsWith(typed()));
function list(on) {
  const ids = on ? matches() : [];
  $('known').hidden = !ids.length;
  $('target').setAttribute('aria-expanded', !!ids.length);
  at = Math.min(at, ids.length - 1);
  if (!ids.length) { at = -1; $('target').removeAttribute('aria-activedescendant'); }
  $('known').replaceChildren(...ids.map((p, i) => {
    const li = document.createElement('li'), id = document.createElement('b'), dots = document.createElement('span');
    const x = document.createElement('button');
    li.id = 'known-' + i;
    li.setAttribute('role', 'option');
    li.setAttribute('aria-selected', i === at);
    id.textContent = pretty(p);
    dots.textContent = '••••••••';
    dots.title = t('Đã nhớ');
    x.type = 'button';
    x.tabIndex = -1;
    x.textContent = t('Xóa');
    x.setAttribute('aria-label', t('Xóa {0} khỏi danh sách', pretty(p)));
    x.onclick = e => { e.stopPropagation(); act('forget', { id: p }).then(() => list(true)); };
    li.onclick = () => choose(p);
    li.append(id, dots, x);
    return li;
  }));
  if (at >= 0) {
    $('target').setAttribute('aria-activedescendant', 'known-' + at);
    $('known').children[at].scrollIntoView({ block: 'nearest' });
  }
}
function choose(p) {
  $('target').value = pretty(p);
  $('tpw').value = '';
  $('remember').checked = true;
  list(false);
  showSaved();
  $('connect').querySelector('.primary').focus();
}
$('target').onclick = () => { at = -1; list(true); };
$('target').onblur = () => list(false);
$('known').onmousedown = e => e.preventDefault(); // keeps the box focused, and so the list open
$('target').onkeydown = e => {
  const open = !$('known').hidden, ids = matches();
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    if (open && ids.length) at = (at + (e.key === 'ArrowDown' ? 1 : -1) + ids.length) % ids.length;
    list(true);
  } else if (open && e.key === 'Enter' && at >= 0) {
    e.preventDefault();
    choose(ids[at]);
  } else if (open && e.key === 'Escape') {
    e.preventDefault();
    list(false);
  }
};
$('connect').onsubmit = async e => {
  e.preventDefault();
  $('cerr').textContent = '';
  if (st.account.need && !st.account.email) {
    after = true;
    open('sign');
    return;
  }
  try {
    await api('connect', { id: $('target').value, password: $('tpw').value, remember: $('remember').checked });
    $('tpw').value = '';
    list(false);
  } catch (x) { $('cerr').textContent = x.message; }
};
for (const t of ['dragover', 'drop']) addEventListener(t, e => e.preventDefault());
document.addEventListener('contextmenu', e => { if (!e.target.closest('input,output')) e.preventDefault(); });
refresh();
setInterval(refresh, 1000);
