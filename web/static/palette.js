(() => {
  const $ = s => document.querySelector(s), dlg = $('#palette');
  if (!dlg) return;
  const q = $('#pq'), list = $('#plist'), fill = dlg.querySelector('[data-fill]'), find = dlg.querySelector('[data-find]'), count = $('#pcount');
  const names = { command: 'Command', snippet: 'Snippet', link: 'Link', page: 'Page', calc: 'Calculate', ask: 'Ask' };
  const pages = [...document.querySelectorAll('aside nav a')].map(a => ({ kind: 'page', name: a.textContent.trim(), href: a.getAttribute('href'), keywords: 'go open', args: [], heat: 0 }));
  let items = null, model = false, shown = [], at = 0, back = null, chosen = null, composing = false, held = '';
  // Two forms of one letter count as the same: é and e, ß and ss, full and half width.
  const fold = s => (s || '').normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().replace(/ß/g, 'ss');
  // Every word must be found: at the start of a word, inside, or as letters in order.
  const score = (it, words) => {
    let sum = 0;
    const name = it.fn, rest = it.fr;
    for (const w of words) {
      let s = 0;
      if (name.startsWith(w)) s = 100; else if (name.includes(' ' + w)) s = 80; else if (name.includes(w)) s = 60; else if ((' ' + rest).includes(' ' + w)) s = 45; else if (rest.includes(w)) s = 25;
      else if (w.length > 1) { let i = 0, first = -1, last = 0; for (let k = 0; k < name.length && i < w.length; k++) if (name[k] === w[i]) { if (first < 0) first = k; last = k; i++; } if (i === w.length) s = Math.max(1, 30 - (last - first - w.length)); }
      if (!s) return 0;
      sum += s;
    }
    return sum / words.length + Math.min(20, it.heat * 6) + (name === words.join(' ') ? 50 : 0);
  };
  const load = async () => {
    const r = await fetch('/app/palette.json', { headers: { Accept: 'application/json' } });
    if (!r.ok) throw new Error();
    const d = await r.json(); model = d.model;
    items = [...d.items, ...pages].map(i => ({ ...i, fn: fold(i.name), fr: fold(`${i.keywords || ''} ${i.slug || ''} ${names[i.kind]} ${i.about || ''}`) }));
  };
  const looksLikeSum = s => /\d/.test(s) && /[-+*/^%(]/.test(s) && /^[\d\s.+\-*/^%(),a-z]+$/i.test(s) && !/[a-z]{6,}/i.test(s);
  const mark = () => {
    [...list.children].forEach((o, i) => o.setAttribute('aria-selected', i === at));
    const o = list.children[at];
    if (o) { q.setAttribute('aria-activedescendant', o.id); o.scrollIntoView({ block: 'nearest' }); } else q.removeAttribute('aria-activedescendant');
  };
  const draw = () => {
    const raw = q.value.trim(), words = fold(raw).split(/\s+/).filter(Boolean);
    if (!items) { list.textContent = 'Loading…'; return; }
    shown = words.length ? items.map(i => [score(i, words), i]).filter(x => x[0] > 0).sort((a, b) => b[0] - a[0]).map(x => x[1]) : items;
    shown = shown.slice(0, 50);
    if (looksLikeSum(raw)) shown.unshift({ kind: 'calc', name: raw, about: 'Calculate this', args: [] });
    if (raw.length > 2) shown.push({ kind: 'ask', name: raw, about: model ? 'Ask the language model' : 'Needs a language model', args: [] });
    at = 0;
    list.replaceChildren(...shown.map((it, i) => {
      const o = document.createElement('div'), k = document.createElement('span'), t = document.createElement('span'), b = document.createElement('b'), s = document.createElement('small');
      o.id = 'po' + i; o.setAttribute('role', 'option'); o.className = 'opt';
      k.className = 'cap k-' + it.kind; k.textContent = names[it.kind]; b.textContent = it.name; s.textContent = it.about || (it.shelf ? (it.shelf === 'team' ? 'Team shelf' : 'My shelf') : ''); t.append(b, s); o.append(k, t);
      o.onmousemove = () => { if (at !== i) { at = i; mark(); } };
      o.onclick = () => choose(it);
      return o;
    }));
    if (!shown.length) { const p = document.createElement('p'); p.className = 'empty'; p.textContent = 'Nothing has this name.'; list.append(p); }
    mark();
    clearTimeout(draw.t); draw.t = setTimeout(() => { count.textContent = shown.length === 1 ? '1 result' : shown.length + ' results'; }, 400);
  };
  const picked = () => {
    const el = document.activeElement;
    if (el && (el.id === 'text' || el.id === 'out') && el.selectionStart !== el.selectionEnd) return ''; // the bench itself knows what is marked
    return document.getElementById('bench') ? '' : String(getSelection() || '').slice(0, 1e6);
  };
  const open = async () => {
    if (dlg.open) { q.select(); return; }
    if (window.bench) window.bench.mark();
    held = picked(); back = document.activeElement;
    fill.hidden = true; find.hidden = false; chosen = null; q.value = '';
    dlg.showModal(); q.focus(); draw();
    try { await load(); draw(); } catch { list.textContent = 'The list could not be loaded. Close this and try again.'; }
  };
  const close = () => { if (dlg.open) dlg.close(); };
  dlg.addEventListener('close', () => { count.textContent = ''; if (back && back.isConnected && !close.kept) back.focus(); close.kept = false; });
  dlg.addEventListener('cancel', e => { if (composing) e.preventDefault(); else if (!fill.hidden) { e.preventDefault(); list_(); } });
  dlg.addEventListener('mousedown', e => { if (e.target === dlg) close(); });
  const list_ = () => { fill.hidden = true; find.hidden = false; q.focus(); };
  const go = (it, args) => {
    const want = { id: it.id, kind: it.kind, name: it.name, args, clip: it.clip };
    if (window.bench) { close.kept = true; close(); window.bench.run(want); return; }
    if (held.trim()) want.text = held;
    try { sessionStorage.setItem('tabstop', JSON.stringify(want)); } catch { delete want.text; sessionStorage.setItem('tabstop', JSON.stringify(want)); }
    location.href = '/app';
  };
  const choose = it => {
    if (it.kind === 'page') { location.href = it.href; return; }
    if (!it.args || !it.args.length) { go(it, {}); return; }
    ask(it, {});
  };
  // ask shows a field for each value. The names and choices come from the shelf as plain text.
  const ask = (it, was, problem) => {
    chosen = it; find.hidden = true; fill.hidden = false;
    $('#pname').textContent = it.name; $('#pabout').textContent = it.about || ''; $('#pbad').textContent = problem || '';
    $('#pargs').replaceChildren(...window.argFields(it.args, was));
    const f = $('#pargs').querySelector('input,select,textarea'); if (f) f.focus();
  };
  window.argFields = (args, was) => args.map((a, i) => {
    const l = document.createElement('label'), v = was[a.name] ?? a.default ?? '';
    l.append(a.name.charAt(0).toUpperCase() + a.name.slice(1));
    let f;
    if (a.options && a.options.length) { f = document.createElement('select'); a.options.forEach(o => f.append(new Option(o, o, false, o === v))); }
    else { f = document.createElement('input'); f.type = a.type === 'date' ? 'date' : 'text'; if (a.type === 'number') f.inputMode = 'decimal'; f.value = v; f.autocomplete = 'off'; }
    f.dataset.arg = a.name; if (a.required) f.required = true;
    l.append(f); return l;
  });
  window.argValues = root => Object.fromEntries([...root.querySelectorAll('[data-arg]')].map(f => [f.dataset.arg, f.value]));
  fill.addEventListener('submit', e => { e.preventDefault(); if (!composing) go(chosen, window.argValues(fill)); });
  fill.querySelector('[data-back]').onclick = list_;
  for (const t of ['compositionstart', 'compositionend']) dlg.addEventListener(t, () => { composing = t === 'compositionstart'; });
  q.addEventListener('input', draw);
  q.addEventListener('keydown', e => {
    if (e.isComposing || e.keyCode === 229) return; // the input method uses these keys itself
    const n = shown.length, to = { ArrowDown: (at + 1) % n, ArrowUp: (at - 1 + n) % n, PageDown: Math.min(n - 1, at + 8), PageUp: Math.max(0, at - 8) }[e.key];
    if (to !== undefined && n) { e.preventDefault(); at = to; mark(); }
    if (e.key === 'Enter') { e.preventDefault(); if (!e.repeat && shown[at]) choose(shown[at]); }
  });
  addEventListener('keydown', e => {
    if (e.isComposing || e.keyCode === 229) return;
    const field = e.target.closest && e.target.closest('input,textarea,select,[contenteditable]');
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'k' || e.key === '/' && !field && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); open(); }
  });
  document.querySelectorAll('[data-palette]').forEach(b => b.onclick = open);
  if (/Mac|iPhone|iPad/.test(navigator.platform)) document.querySelectorAll('.opener kbd').forEach(k => { k.textContent = '⌘ K'; });
  const start = async (id, args, problem) => { if (window.bench) window.bench.mark(); back = document.activeElement; await load(); const it = items.find(i => i.id === id); if (!it) return; if (it.args.length) { if (!dlg.open) dlg.showModal(); ask(it, args || {}, problem); } else go(it, {}); };
  window.palette = { open, start };
  document.querySelectorAll('[data-run]').forEach(b => b.onclick = () => start(+b.dataset.run));
  document.querySelectorAll('[data-again]').forEach(b => b.onclick = () => { sessionStorage.setItem('tabstop', JSON.stringify({ text: document.getElementById('was').textContent })); location.href = '/app'; });
})();
