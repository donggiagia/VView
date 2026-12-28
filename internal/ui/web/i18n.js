'use strict';
// Text is written in Vietnamese, here as in the Go code. words.js, made by
// internal/i18n, has it in the other languages.
let lang = LANG;
const GTK = !/Chrome/.test(navigator.userAgent); // WebKitGTK, on Linux
document.documentElement.classList.toggle('gtk', GTK);
const LOCALE = { zh: 'zh-Hans' };

function t(key, ...args) {
  const w = WORDS[key], i = LANGS.findIndex(l => l[0] === lang) - 1;
  return (w && i >= 0 ? w[i] : key).replace(/\{(\d)\}/g, (m, n) => args[n] ?? m);
}

// tr translates a finished message, such as an error from the other machine,
// in which the gaps are already filled in.
const PATTERNS = Object.keys(WORDS).filter(k => k.includes('{0}')).map(k => [k,
  new RegExp('^' + k.split(/\{\d\}/).map(s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('(.+?)') + '$'),
  [...k.matchAll(/\{(\d)\}/g)].map(m => +m[1])]);
function tr(text) {
  if (!text || WORDS[text]) return t(text || '');
  for (const [key, re, order] of PATTERNS) {
    const m = re.exec(text);
    if (!m) continue;
    const args = [];
    order.forEach((n, i) => { args[n] = m[i + 1]; });
    return t(key, ...args);
  }
  return text;
}

// What stands in the page itself.
const still = [];
{
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const n = walk.currentNode, m = /^(\s*)([^]*?)(\s*)$/.exec(n.data);
    if (WORDS[m[2]]) still.push(() => { n.data = m[1] + t(m[2]) + m[3]; });
  }
  for (const a of ['title', 'placeholder', 'aria-label']) {
    for (const e of document.querySelectorAll(`[${a}]`)) {
      const key = e.getAttribute(a);
      if (WORDS[key]) still.push(() => e.setAttribute(a, t(key)));
    }
  }
}
function setLang(code) {
  lang = code;
  document.documentElement.lang = LOCALE[code] || code;
  for (const f of still) f();
}
setLang(lang);

// What goes wrong in a page belongs in the log.
function oops(x) {
  console.error(x);
  const text = `${x} ${(x && x.stack) || ''}`;
  fetch('api/oops', { method: 'POST', body: JSON.stringify({ text }) }).catch(() => {});
}
addEventListener('error', e => oops(e.error || e.message));
addEventListener('unhandledrejection', e => oops(e.reason));
