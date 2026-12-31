// Drives a VView page over WebView2's debugging port.
//   node page.js PORT viewer SHOT_DIR   control window, opposite "e2e host"
//   node page.js PORT signin SHOT_DIR SERVER LOG ID PASSWORD   languages, saved list and signing
//                                       in, with "cf dev --mode signin" writing to LOG
//   node page.js PORT host SHOT_DIR     chat and main windows, opposite "e2e talk"
//   node page.js PORT wake SHOT_DIR     sleep and waking, with part of the page's data folder in WEBDIR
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
    const text = k === 'Enter' ? '\r' : undefined; // a button is pressed by the character, not the key
    for (const type of [text ? 'keyDown' : 'rawKeyDown', 'keyUp']) await cmd('Input.dispatchKeyEvent', { type, key: k, code, windowsVirtualKeyCode: vk, text: type === 'keyDown' ? text : undefined });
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

// The question about a file is a window of its own, answered through "e2e desk".
const desk = (...a) => require('child_process').execFileSync(process.env.E2E, ['desk', process.env.DESK, ...a]).toString();
const seen = what => desk('list').split('\n').some(l => what.test(l));
async function appears(what) {
  for (let i = 0; i < 50; i++, await sleep(100)) if (seen(what)) { await sleep(800); return true; } // it ignores hasty answers
  return false;
}
const question = /^"VView" /, saveAs = /^"Lưu file/;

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
  await p.click('#min');
  await sleep(400);
  const me = "'VView '+document.getElementById('peer').textContent";
  const shown = async () => { const t = `"${await p.js(me)}"`; return desk('list').split('\n').find(l => l.startsWith(t)) || 'gone'; };
  check('goes to the taskbar', (await shown()).includes('minimized'), await shown());
  desk('restore', await p.js(me));
  await sleep(400);
  check('comes back as it was', !(await shown()).includes('minimized'), await shown());
  await p.click('#full');
  await p.until('full screen once more', 'innerWidth===screen.width && innerHeight===screen.height');
  await p.click('#pull');
  await p.click('#min');
  await sleep(400);
  check('from full screen to the taskbar', (await shown()).includes('minimized'));
  desk('restore', await p.js(me));
  await p.until('and back to full screen', 'innerWidth===screen.width && innerHeight===screen.height');
  await p.click('#pull');
  await p.click('#full');
  await p.until('in a window again', 'innerWidth<screen.width');
  await p.until('back to one monitor', "document.getElementById('screen').width===1440");
  await p.until('all features on', "!document.getElementById('sound').disabled && !document.getElementById('file').disabled && !document.getElementById('reboot').disabled");
  await sleep(500);
  await p.shot('v1-toolbar');
  await p.key('F1', 'F1', 112);
  check('F1 opens chat', await p.js("!document.getElementById('talk').hidden && document.activeElement.tagName==='TEXTAREA'"));
  await p.type('ping');
  await p.key('Enter', 'Enter', 13);
  await p.until('answer arrives', "[...document.querySelectorAll('.theirs')].map(e=>e.textContent).join('|').includes('pong')");
  check('asked about the file', await appears(question));
  await p.until('waits for the user', "!!document.querySelector('.theirs.file[data-state=ask]')");
  desk('shot', 'VView', dir + '/v5-question.png');
  desk('press', '100');
  check('asked where to put it', await appears(saveAs));
  desk('shot', 'Lưu file vào đâu?', dir + '/v5-place.png');
  desk('save');
  await p.until('file arrives', "!!document.querySelector('.theirs.file[data-state=ok]')");
  check('file is where it was put', fs.readFileSync(process.env.VFILES + '/từ máy kia.txt', 'utf8') === 'hello');
  const f = `${dir}/ảnh gửi đi.bin`;
  fs.writeFileSync(f, Buffer.alloc(5 << 20, 7));
  await p.attach([f]);
  await p.until('file sent', "!!document.querySelector('.mine.file[data-state=ok]')");
  await p.shot('v2-chat');
  check('chat is a small panel', await p.js("(()=>{const r=document.getElementById('talk').getBoundingClientRect(),s=document.getElementById('stage');return r.height<=380 && r.width<=270 && s.clientWidth===innerWidth})()"));
  await p.click('#tuck');
  check('chat tucks away to a tab', await p.js("document.getElementById('talk').hidden && !document.getElementById('tab').hidden"));
  await p.js("send({t:'chat',s:'ping'})");
  await p.until('news is counted, not shown', "document.getElementById('talk').hidden && document.getElementById('unread').textContent==='1'");
  await p.shot('v2-tab');
  check('asked again', await appears(question));
  desk('press', '2');
  await p.until('declined', "document.querySelectorAll('.theirs.file[data-state=fail]').length===1");
  check('a refusal is not news', await p.js("document.getElementById('unread').textContent==='1'"));
  await p.click('#tab');
  check('the tab opens it', await p.js("!document.getElementById('talk').hidden && document.getElementById('tab').hidden"));
  check('at the latest line', await p.js("(()=>{const l=document.querySelector('.lines');return l.scrollHeight-l.scrollTop-l.clientHeight<2})()"));
  await p.shot('v2-chat2');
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
  check('toolbar stays on one row', await p.js("document.getElementById('bar').clientHeight") < 50);
  await p.key('F1', 'F1', 112); await p.key('F1', 'F1', 112);
  check('F1 closes chat', await p.js("document.getElementById('talk').hidden"));
  check('no page errors', !p.errors.length, p.errors.join('\n'));
  const asks = "document.getElementById('dleave').open && document.activeElement.textContent==='Không'";
  await p.click('#stop');
  check('asks before ending, No chosen', await p.js(asks));
  await p.shot('v4-leave');
  await p.key('Enter', 'Enter', 13);
  check('Enter keeps the session', await p.js("!document.getElementById('dleave').open && live"));
  const { execFileSync } = require('child_process');
  const title = await p.js("'VView '+document.getElementById('peer').textContent");
  const press = () => execFileSync(process.env.E2E, ['desk', process.env.DESK, 'close', title]);
  press();
  await p.until('the X asks too', asks);
  await p.key('Escape', 'Escape', 27);
  await sleep(300);
  check('Esc keeps the session', await p.js("!document.getElementById('dleave').open && live"));
  await p.click('#stop');
  p.click('#leave');
  await sleep(1500);
  check('window closed after a yes', !(await fetch(`http://127.0.0.1:${port}/json`).then(r => r.text(), () => '')).includes('viewer.html'));
}

// The other machine falls silent, and comes back with a new connection only.
async function drop() {
  const { spawn } = require('child_process');
  const again = () => spawn(process.env.E2E, ['host', process.env.SRV, 'testpass99'], { stdio: 'ignore' });
  let h = again();
  const p = await open('viewer.html');
  await p.until('connected', "document.getElementById('veil').hidden");
  await p.until('asks how to show it', "document.getElementById('dview').open");
  await sleep(200);
  await p.click('#dview .primary');
  const sum = "(()=>{const d=ctx.getImageData(0,400,1440,80).data;let s=0;for(let i=0;i<d.length;i+=40)s=(s*31+d[i])|0;return s})()";
  const moves = async () => { const a = await p.js(sum); await sleep(700); return a !== await p.js(sum); };
  check('the picture moves', await moves());
  await p.js("veils=0;new MutationObserver(()=>{if(!document.getElementById('veil').hidden)veils++}).observe(document.getElementById('veil'),{attributes:true})");
  h.kill();
  h = again();
  const t0 = Date.now();
  await p.until('says that the line is weak', "document.getElementById('note').textContent.includes('chập chờn')");
  await p.shot('d1-weak');
  await p.until('goes on over a new connection', "live && !weak && !document.getElementById('note').textContent", 20000);
  console.log('     back after', Date.now() - t0, 'ms');
  check('the picture moves again', await moves());
  check('the picture was never covered', await p.js('veils') === 0);
  await p.shot('d2-back');
  check('no page errors', !p.errors.length, p.errors.join('\n'));
  h.kill(); // and now it is gone for longer
  await p.until('says so in the end', "!document.getElementById('veil').hidden && document.getElementById('msg').textContent.includes('đang nối lại')", 40000);
  h = again();
  await p.until('comes back by itself', "document.getElementById('veil').hidden", 20000);
  check('the picture moves once more', await moves());
  await p.js("send({t:'close'})").catch(() => {});
  h.kill();
}

// This machine goes to sleep, which cuts every connection of the page, also the
// one to VView itself. Ending WebView2's network process does the same.
async function wake() {
  const { spawn, execFileSync } = require('child_process');
  const nap = () => execFileSync('powershell.exe', ['-NoProfile', '-Command', `$p = @(Get-CimInstance Win32_Process -Filter "Name='msedgewebview2.exe'" |
    Where-Object { $_.CommandLine -like '*NetworkService*' -and $_.CommandLine -like "*$env:WEBDIR*" }); $p | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }; $p.Count`]).toString().trim();
  const again = () => spawn(process.env.E2E, ['host', process.env.SRV, 'testpass99'], { stdio: 'ignore' });
  const p = await open('viewer.html'); // the other machine is off
  const ways = "['#connect','#close'].every(q=>document.querySelector(q)?.checkVisibility())";
  await p.until('not there: offers to connect again or close', ways, 30000);
  await p.shot('w0-off');
  console.log('     processes ended:', nap());
  await sleep(1500);
  check('the same after sleep', await p.js(ways));
  let h = again();
  await sleep(1500);
  await p.click('#connect');
  await p.until('connected', "document.getElementById('veil').hidden");
  if (bad) return;
  await p.until('asks how to show it', "document.getElementById('dview').open");
  await sleep(200);
  await p.click('[value=full]');
  await p.click('#dview .primary');
  await p.until('full screen', 'innerWidth===screen.width && innerHeight===screen.height');
  const sum = "(()=>{const d=ctx.getImageData(0,400,1440,80).data;let s=0;for(let i=0;i<d.length;i+=40)s=(s*31+d[i])|0;return s})()";
  const moves = async () => { const a = await p.js(sum); await sleep(700); return a !== await p.js(sum); };
  const back = async (name, ms = 15000) => { await p.until(name, "live && document.getElementById('veil').hidden", ms); await sleep(500); check('the picture moves', await moves()); };
  const title = 'VView ' + await p.js("document.getElementById('peer').textContent");
  const line = () => desk('list').split('\n').find(l => l.startsWith(`"${title}"`)) || 'gone';
  check('the picture moves', await moves());
  check('full screen can be minimized from the taskbar', !line().includes('without'), line());

  await p.js("veils=0;new MutationObserver(()=>{if(!document.getElementById('veil').hidden)veils++}).observe(document.getElementById('veil'),{attributes:true})");
  console.log('     processes ended:', nap());
  await p.until('notices', 'veils>0');
  await p.shot('w1-woke');
  await back('comes back by itself');
  await p.shot('w2-back');
  check('still full screen, nothing asked', await p.js("innerWidth===screen.width && !document.querySelector('dialog[open]')"));
  await p.click('#pull');
  await p.click('#min');
  await sleep(500);
  check('can be minimized', line().includes(' minimized'), line());
  desk('restore', title);
  await sleep(500);
  await p.js("send({t:'chat',s:'ping'})");
  await p.until('chat works', "[...document.querySelectorAll('.theirs')].some(e=>e.textContent.includes('pong'))");

  h.kill(); // the other machine is gone, and this one sleeps meanwhile
  await p.until('says that it is gone', "!document.getElementById('veil').hidden", 40000);
  check('offers both ways out', await p.js(ways));
  await p.shot('w3-gone');
  console.log('     processes ended:', nap());
  await sleep(1500);
  h = again();
  await back('comes back once it is there');

  await p.js("ws.onclose=null;ws.close()"); // the page is lost to VView for good
  await sleep(500);
  desk('close', title);
  await sleep(1500);
  check('the taskbar closes it then', line() === 'gone', line());
  h.kill();
}

async function host() {
  const asked = await appears(question);
  check('asked about the file', asked);
  desk('shot', 'VView', dir + '/h5-question.png');
  desk('press', '100');
  check('asked where to put it', await appears(saveAs));
  desk('save');
  const c = await open('chat.html');
  await c.until('message and file shown', "[...document.querySelectorAll('.theirs')].some(e=>e.textContent.includes('Chào anh')) && !!document.querySelector('.theirs.file[data-state=ok]')");
  await c.click('textarea');
  await c.type('Anh nhận được rồi');
  await c.click('[type=submit]');
  await c.until('own message shown', "!!document.querySelector('.mine')");
  await c.js("talk.add([new File([new Uint8Array(3000000)],'biên bản.pdf'), new File([],'rỗng.txt')])");
  await c.until('files sent', "document.querySelectorAll('.mine.file[data-state=ok]').length===2");
  await c.shot('h1-chat');
  const line = () => desk('list').split('\n').find(l => l.startsWith('"VView – Chat"')) || 'gone';
  const before = line();
  check('chat is above others and not in the taskbar', before.includes('not in taskbar topmost'), before);
  await c.click('#tuck');
  await c.until('chat tucks away to a tab', 'innerWidth<80');
  await sleep(200);
  const w = line().match(/at (\d+),\d+ size (\d+)x(\d+)/).slice(1).map(Number);
  check('the tab touches the right edge', w[0] + w[1] === await c.js('Math.round(screen.width*devicePixelRatio)') && w[1] < 60 && w[2] < 160, line());
  await c.js("(()=>{count(0);seen.clear();v=-1;return refresh()})()"); // as if all had just come
  await c.until('news is counted', "document.getElementById('unread').textContent==='2'");
  await c.shot('h1-tab');
  await c.click('#tab');
  await c.until('the tab opens it', "innerWidth>80 && document.getElementById('unread').hidden && document.activeElement.tagName==='TEXTAREA'");
  await sleep(200);
  check('back where it was', line() === before, line());
  // The main window went away when control began. Someone here opens it again.
  const pages = async () => (await fetch(`http://127.0.0.1:${port}/json`)).text();
  check('main window put away', !(await pages()).includes('main.html'));
  require('child_process').execFileSync(process.env.E2E, ['desk', process.env.DESK, 'run', process.env.EXE]);
  const m = await open('main.html');
  await m.until('main window says who', "!document.getElementById('active').hidden");
  await sleep(300);
  await m.shot('h2-main');
  check('footer fits', await m.js("document.querySelector('footer').scrollWidth<=innerWidth && document.body.scrollHeight<=innerHeight"));
  check('no page errors', !c.errors.length && !m.errors.length, [...c.errors, ...m.errors].join('\n'));
  await c.click('#kick');
  await c.until('session ended', "document.getElementById('with').textContent.includes('kết thúc')");
  await c.until('chat is off', "document.querySelector('textarea').disabled");
  await c.click('#tuck');
  await m.until('red bar gone', "document.getElementById('active').hidden");
  await m.click('#about');
  check('websites', await m.js("document.getElementById('sites').textContent==='www.donggiagia.com | www.vietit.com.vn' && document.activeElement.type==='submit'"));
  await sleep(200);
  await m.shot('h4-about');
  await m.js("document.getElementById('dabout').close()");
  // The tray menu cannot be pressed on a hidden desktop; this is what it opens.
  await m.js("open('quit')");
  await m.shot('h3-quit');
  check('quit asks, No chosen', await m.js("document.activeElement.textContent==='Không'"));
  await m.click('#dquit .primary');
  check('No keeps VView running', await m.js("api('state').then(s=>s.online && !document.getElementById('dquit').open)"));
  for (let i = 0; i < 60 && line() !== 'gone'; i++) await sleep(200);
  check('the tab goes away after the session', line() === 'gone', line());
  await m.click('#hide');
}

// The question as asked from the tray: a no puts the window away, a yes ends VView.
async function quit() {
  const m = await open('main.html');
  await m.until('loaded', 'typeof st === "object" && !!st.id');
  await m.js("open('quit-only')");
  if (process.argv[5] === 'no') await m.key('Enter', 'Enter', 13); else m.click('#quit');
  await sleep(1500);
}

// The last code the trial server would have mailed.
async function mailedCode(log) {
  for (let i = 0; i < 40; i++, await sleep(250)) {
    const code = [...fs.readFileSync(log, 'utf8').matchAll(/Subject: (\d{6})/g)].at(-1);
    if (code) return code[1];
  }
  throw new Error('no mail');
}

async function signin() {
  const [server, log, id, password] = process.argv.slice(5);
  const m = await open('main.html');
  await m.until('page ready', "typeof st === 'object' && !!st.lang");
  await m.js(`act('settings', { server: ${JSON.stringify(server)}, restart: false, lang: 'vi' })`);
  await m.until('online', 'st.online && !!st.account.methods');
  check('asks for a sign-in', await m.js("st.account.need && !st.account.email && !document.getElementById('who').hidden"));

  await m.js("open('sign')");
  for (const code of ['vi', 'en', 'zh', 'ja', 'ko', 'ru', 'fr', 'de']) {
    await m.js(`document.getElementById('lang').value='${code}';document.getElementById('lang').onchange({target:document.getElementById('lang')})`);
    await m.until('language ' + code, `lang==='${code}' && document.getElementById('lang').value==='${code}'`);
    // Nothing may be cut off, in the window or in any dialog.
    for (const d of ['', 'sign', 'secure', 'wake', 'password', 'server', 'quit', 'about']) {
      await m.js(d ? `open('${d}')` : "document.querySelectorAll('dialog[open]').forEach(d=>d.close())");
      const cut = await m.js(`[...document.querySelectorAll('button,label,p,h1,h2,span,output,select')].filter(e=>{const r=e.getBoundingClientRect();
        return r.width && (e.scrollWidth>e.clientWidth+1 && getComputedStyle(e).display!=='inline' || r.right>innerWidth+1 || r.bottom>innerHeight+1 || r.top<-1)}).map(e=>e.id+':'+e.textContent.trim().slice(0,30)).join(' | ')`);
      check(`${code} ${d || 'window'} fits`, !cut, cut);
      if (!d || d === 'sign' || d === 'secure' || d === 'wake') await m.shot(`lang-${code}-${d || 'window'}`);
    }
    await m.js("document.querySelectorAll('dialog[open]').forEach(d=>d.close())");
  }
  await m.js("act('settings', { lang: 'vi' })");

  // Connecting asks for the sign-in first, then goes ahead by itself.
  await m.js(`document.getElementById('target').value='${id}';document.getElementById('tpw').value='${password}'`);
  await m.click('#connect .primary');
  await m.until('sign-in asked for', "document.getElementById('dsign').open");
  await m.js("document.getElementById('email').value='not an address'");
  await m.click('#sendcode');
  await m.until('bad address refused', "document.querySelector('#dsign .error').textContent==='Email không hợp lệ'");
  await m.js("document.getElementById('email').value='nguoi.thu@example.com'");
  await m.click('#sendcode');
  await m.until('code step', "!document.getElementById('s-code').hidden && document.getElementById('codeto').textContent.includes('nguoi.thu@example.com')");
  await m.shot('sign-code');
  const right = await mailedCode(log);
  await m.js(`document.getElementById('code').value='${right === '111111' ? '222222' : '111111'}'`);
  await m.click('#checkcode');
  await m.until('wrong code refused', "document.querySelector('#dsign .error').textContent.startsWith('Mã không đúng')");
  await m.js(`document.getElementById('code').value='${right.slice(0, 3)} ${right.slice(3)}'`);
  await m.click('#checkcode');
  await m.until('signed in', "st.account.email==='nguoi.thu@example.com' && !document.getElementById('dsign').open");
  await m.until('machine remembered', `st.peers.includes('${id}')`, 20000);
  const v = await open('viewer.html');
  await v.until('control window live', "document.getElementById('veil').hidden");
  await v.js("send({t:'close'})").catch(() => {});

  await m.js("document.getElementById('target').value='';document.getElementById('tpw').value=''");
  await m.click('#target');
  await m.until('list on click', "!document.getElementById('known').hidden && document.querySelectorAll('#known li').length===1");
  await m.shot('list');
  check('password stays hidden', await m.js(`!document.documentElement.outerHTML.includes('${password}') && !JSON.stringify(st).includes('${password}')`));
  await m.click('#known li b');
  check('choosing fills the form', await m.js(`document.getElementById('target').value.replace(/ /g,'')==='${id}' && document.getElementById('tpw').placeholder.length===8`));
  await m.shot('chosen');
  await m.js("open('sign')");
  await m.shot('sign-in-done');
  await m.click('#signout');
  await m.until('signed out', "!st.account.email && !document.getElementById('s-pick').hidden");
  const odd = m.errors.filter(e => !/422 .*\/api\/(signin|code)$/.test(e)); // the two refusals above
  check('no page errors', !odd.length, odd.join('\n'));
}

({ viewer, host, quit, signin, drop, wake })[what]().then(() => process.exit(bad ? 1 : 0), e => { console.log('BAD ', e); process.exit(1); });
