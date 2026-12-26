// Drives a VView page over WebView2's debugging port.
//   node page.js PORT viewer SHOT_DIR   control window, opposite "e2e host"
//   node page.js PORT host SHOT_DIR     chat and main windows, opposite "e2e talk"
const fs = require('fs');
const [port, what, dir] = process.argv.slice(2);
const sleep = t => new Promise(r => setTimeout(r, t));
let bad = 0;
const check = (name, ok, extra = '') => { if (!ok) bad++; console.log(ok ? 'ok  ' : 'BAD ', name, extra); };

async function open(page) {
  let t;
  for (let i = 0; i < 60 && !t; i++) {
    try { t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.url.includes(page)); } catch { /* not up yet */ }
    if (!t) await sleep(250);
  }
  if (!t) throw new Error('no page ' + page);
  const ws = new WebSocket(t.webSocketDebuggerUrl);
  await new Promise(r => { ws.onopen = r; });
  let id = 0;
  const wait = {}, errors = [];
  ws.onmessage = m => {
    const d = JSON.parse(m.data);
    if (d.id) wait[d.id](d.result || d.error);
    if (d.method === 'Runtime.exceptionThrown') errors.push(d.params.exceptionDetails.exception?.description || d.params.exceptionDetails.text);
    if (d.method === 'Log.entryAdded' && d.params.entry.level === 'error') errors.push(d.params.entry.text + ' ' + d.params.entry.url);
  };
  const cmd = (method, params = {}) => new Promise(r => { wait[++id] = r; ws.send(JSON.stringify({ id, method, params })); });
  await cmd('Runtime.enable'); await cmd('Log.enable'); await cmd('DOM.enable');
  const js = async e => {
    const r = await cmd('Runtime.evaluate', { expression: e, returnByValue: true, awaitPromise: true });
    if (r.exceptionDetails) throw new Error(e + ': ' + r.exceptionDetails.exception?.description);
    return r.result?.value;
  };
  const until = async (name, e, ms = 10000) => {
    let v;
    for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) {
      try { v = await js(e); } catch (x) { v = x.message; continue; } // the page may still be loading
      if (v) return check(name, true);
    }
    check(name, false, String(v));
  };
  const click = async sel => {
    const r = await js(`(()=>{const r=document.querySelector(${JSON.stringify(sel)}).getBoundingClientRect();return [r.x+r.width/2,r.y+r.height/2,r.width]})()`);
    if (!r[2]) check('visible ' + sel, false);
    for (const type of ['mousePressed', 'mouseReleased']) await cmd('Input.dispatchMouseEvent', { type, x: r[0], y: r[1], button: 'left', clickCount: 1 });
    await sleep(150);
  };
  const key = async (k, code, vk) => {
    for (const type of ['rawKeyDown', 'keyUp']) await cmd('Input.dispatchKeyEvent', { type, key: k, code, windowsVirtualKeyCode: vk });
    await sleep(150);
  };
  const shot = async name => {
    const r = await cmd('Page.captureScreenshot', { format: 'png' });
    if (r.data) fs.writeFileSync(`${dir}/${name}.png`, Buffer.from(r.data, 'base64')); else check('picture ' + name, false, JSON.stringify(r));
  };
  const attach = async files => {
    const { root } = await cmd('DOM.getDocument');
    const { nodeId } = await cmd('DOM.querySelector', { nodeId: root.nodeId, selector: 'input[type=file]' });
    await cmd('DOM.setFileInputFiles', { files, nodeId });
  };
  return { cmd, js, until, click, key, shot, attach, errors, type: text => cmd('Input.insertText', { text }), close: () => ws.close() };
}

async function viewer() {
  const p = await open('viewer.html');
  await p.until('connected', "document.getElementById('veil').hidden");
  await p.until('asks how to show it', "document.getElementById('dview').open");
  await sleep(200);
  await p.shot('v0-ask');
  check('three choices of monitor', await p.js("document.querySelectorAll('#which input').length") === 3);
  await p.click('#which label:last-child');
  await p.click('[value=full]');
  await p.click('#dview .primary');
  await p.until('both monitors in one picture', "document.getElementById('screen').width===2464 && document.getElementById('screen').height===900");
  await p.until('covers the whole monitor', 'innerWidth===screen.width && innerHeight===screen.height');
  await sleep(300);
  await p.shot('v0-full');
  await p.click('#pull');
  check('toolbar comes down', await p.js("getComputedStyle(document.getElementById('bar')).visibility==='visible'"));
  await p.shot('v0-full-bar');
  await p.click('#full');
  await p.until('back in a window', 'innerWidth<screen.width');
  await p.js("(()=>{const c=document.getElementById('mon');c.value='0';c.dispatchEvent(new Event('change'))})()");
  const tall = () => p.js("document.getElementById('stage').clientHeight");
  const with_ = await tall();
  await p.click('#slim');
  check('toolbar put away', await tall() > with_ + 30 && await p.js("getComputedStyle(document.getElementById('bar')).visibility==='hidden'"));
  await p.js("note('Thông báo thử',400)");
  await p.shot('v0-slim');
  await p.click('#pull');
  check('toolbar back', await tall() === with_ && await p.js("document.getElementById('pull').hidden"));
  await p.until('back to one monitor', "document.getElementById('screen').width===1440");
  await p.until('all features on', "!document.getElementById('sound').disabled && !document.getElementById('file').disabled && !document.getElementById('reboot').disabled");
  await sleep(500);
  await p.shot('v1-toolbar');
  await p.key('F1', 'F1', 112);
  check('F1 opens chat', await p.js("!document.getElementById('talk').hidden && document.activeElement.tagName==='TEXTAREA'"));
  await p.type('ping');
  await p.key('Enter', 'Enter', 13);
  await p.until('answer and file arrive', "[...document.querySelectorAll('.theirs')].map(e=>e.textContent).join('|').includes('pong') && !!document.querySelector('.theirs.file[data-state=ok]')");
  const f = `${dir}/ảnh gửi đi.bin`;
  fs.writeFileSync(f, Buffer.alloc(5 << 20, 7));
  await p.attach([f]);
  await p.until('file sent', "!!document.querySelector('.mine.file[data-state=ok]')");
  await p.shot('v2-chat');
  await p.click('#sound');
  check('sound on', await p.js("document.getElementById('sound').getAttribute('aria-pressed')==='true'"));
  await sleep(1500);
  const peak = () => p.js("new Promise(r=>{player.port.onmessage=m=>r(m.data);player.port.postMessage('peak')})");
  await peak(); await sleep(500);
  const on = await peak();
  check('sound is played', on > 0.002 && on < 0.004, 'peak ' + on);
  await p.click('#sound');
  await sleep(500); await peak(); await sleep(400);
  check('sound off', await peak() === 0);
  await p.js("(()=>{const c=document.getElementById('combo');c.value='!reboot';c.dispatchEvent(new Event('change'))})()");
  await sleep(200);
  await p.shot('v3-restart');
  await p.click('#dreboot [value=cancel]');
  check('restart can be declined', !(await p.js("document.getElementById('dreboot').open")));
  await p.js("(()=>{const c=document.getElementById('combo');c.value='!reboot';c.dispatchEvent(new Event('change'))})()");
  await p.click('#force');
  await p.click('#dreboot .primary');
  await p.until('restart confirmed', "document.getElementById('note').textContent.includes('khởi động lại')");
  await p.key('F1', 'F1', 112); await p.key('F1', 'F1', 112);
  check('F1 closes chat', await p.js("document.getElementById('talk').hidden"));
  check('no page errors', !p.errors.length, p.errors.join('\n'));
  await p.click('#stop');
}

async function host() {
  const c = await open('chat.html');
  await c.until('message and file shown', "[...document.querySelectorAll('.theirs')].some(e=>e.textContent.includes('Chào anh')) && !!document.querySelector('.theirs.file[data-state=ok]')");
  await c.click('textarea');
  await c.type('Anh nhận được rồi');
  await c.click('[type=submit]');
  await c.until('own message shown', "!!document.querySelector('.mine')");
  await c.js("talk.add([new File([new Uint8Array(3000000)],'biên bản.pdf'), new File([],'rỗng.txt')])");
  await c.until('files sent', "document.querySelectorAll('.mine.file[data-state=ok]').length===2");
  await c.shot('h1-chat');
  const m = await open('main.html');
  await m.until('main window says who', "!document.getElementById('active').hidden");
  await sleep(300);
  await m.shot('h2-main');
  check('footer fits', await m.js("document.querySelector('footer').scrollWidth<=innerWidth && document.body.scrollHeight<=innerHeight"));
  check('no page errors', !c.errors.length && !m.errors.length, [...c.errors, ...m.errors].join('\n'));
  await c.click('#kick');
  await c.until('session ended', "document.getElementById('with').textContent.includes('kết thúc')");
  await c.until('chat is off', "document.querySelector('textarea').disabled");
  await m.until('red bar gone', "document.getElementById('active').hidden");
  await m.click('#hide');
}

({ viewer, host })[what]().then(() => process.exit(bad ? 1 : 0), e => { console.log('BAD ', e); process.exit(1); });
