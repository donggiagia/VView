'use strict';
// The conversation: messages and files. Used by the control window and by the
// chat window of the machine being controlled.
function setupTalk({ root, say, cancel, folder, note, close }) {
  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  };
  const list = root.querySelector('.lines'), box = root.querySelector('textarea');
  const pick = root.querySelector('input[type=file]'), waiting = root.querySelector('.waiting');
  const rows = new Map(), queue = [];
  let on = false, busy = false;

  const size = n => {
    const u = ['B', 'KB', 'MB', 'GB', 'TB'];
    let i = 0;
    for (; n >= 1000 && i < 4; i++) n /= 1024;
    return n.toLocaleString(lang, { maximumFractionDigits: i && n < 100 ? 1 : 0 }) + ' ' + u[i];
  };
  const stateText = it => ({
    wait: t('Đang chờ'),
    ask: it.mine ? t('Đang chờ máy kia đồng ý') : t('Đang chờ bạn đồng ý'),
    run: t('{0}% của {1}', it.size ? Math.floor(it.done / it.size * 100) : 0, size(it.size)),
    ok: it.mine ? t('Đã gửi, {0}', size(it.size)) : t('Đã nhận, {0}', size(it.size)),
    stop: t('Đã hủy'),
    fail: tr(it.err) || t('Không gửi được'),
  })[it.state];

  function fill(row, it) {
    if (!it.state) { row.textContent = it.text; return; }
    const moving = ['run', 'wait', 'ask'].includes(it.state);
    if (row.dataset.state !== it.state) {
      row.dataset.state = it.state;
      row.replaceChildren(el('b', '', it.name), el('span', 'how'));
      if (moving) {
        const p = el('progress');
        p.setAttribute('aria-label', it.name);
        const b = el('button', '', t('Hủy'));
        b.type = 'button';
        b.onclick = () => cancel(it.id);
        row.append(p, b);
      } else if (it.state === 'ok' && !it.mine) {
        const b = el('button', '', t('Mở thư mục'));
        b.type = 'button';
        b.onclick = () => folder(it.id);
        row.append(b);
      }
    }
    row.querySelector('.how').textContent = stateText(it);
    if (moving) { const p = row.querySelector('progress'); p.max = it.size || 1; p.value = it.done; }
  }
  function item(it) {
    const end = list.scrollHeight - list.scrollTop - list.clientHeight < 40;
    let row = rows.get(it.id);
    if (row) row.it = it;
    else {
      row = el('li', (it.mine ? 'mine' : 'theirs') + (it.state ? ' file' : ''));
      row.it = it;
      rows.set(it.id, row);
      list.append(row);
    }
    fill(row, it);
    if (end || it.mine) list.scrollTop = list.scrollHeight;
  }
  const count = () => {
    waiting.hidden = !queue.length;
    waiting.textContent = t('Còn {0} file đang chờ', queue.length);
  };
  // One at a time: the browser allows few requests at once, and a waiting
  // file must not keep the cancel button from getting through.
  async function next() {
    if (busy) return;
    busy = true;
    while (queue.length && on) {
      const f = queue.shift();
      count();
      try {
        await fetch('api/upload?name=' + encodeURIComponent(f.name), { method: 'POST', body: f });
      } catch { /* its line already says what happened */ }
    }
    busy = false;
  }
  function add(files) {
    if (!on) { note(t('Chưa kết nối nên chưa gửi được file')); return; }
    queue.push(...files);
    count();
    next();
  }
  function submit() {
    const text = box.value.trim();
    if (!text || !on) return;
    box.value = '';
    say(text);
  }
  root.querySelector('form').onsubmit = e => { e.preventDefault(); submit(); };
  box.onkeydown = e => {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); submit(); }
    if (e.key === 'Escape' && close) close();
  };
  root.querySelector('.clip').onclick = () => pick.click();
  pick.onchange = () => { add([...pick.files]); pick.value = ''; };

  // Without these a file dropped on the page would replace it.
  addEventListener('dragover', e => { e.preventDefault(); e.dataTransfer.dropEffect = on ? 'copy' : 'none'; });
  addEventListener('drop', e => {
    e.preventDefault();
    const files = [];
    for (const i of e.dataTransfer.items) {
      if (i.kind !== 'file') continue;
      if (i.webkitGetAsEntry()?.isDirectory) note(t('Chưa gửi được cả thư mục. Nén thành một file rồi gửi'));
      else files.push(i.getAsFile());
    }
    if (files.length) add(files);
  });
  return {
    item, add,
    focus: () => box.focus(),
    latest: () => { list.scrollTop = list.scrollHeight; },
    relabel() { for (const row of rows.values()) { delete row.dataset.state; fill(row, row.it); } count(); },
    clear() { rows.clear(); list.replaceChildren(); },
    enable(v) {
      on = v;
      box.disabled = root.querySelector('.clip').disabled = root.querySelector('[type=submit]').disabled = !v;
      if (!v) { queue.length = 0; count(); }
    },
  };
}
