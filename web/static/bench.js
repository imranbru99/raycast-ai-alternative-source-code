(() => {
  const $ = s => document.querySelector(s), text = $('#text'), out = $('#out'), said = $('#said'), bad = $('#problem'), past = [];
  let last = null, busy = null, marked = null;
  const nf = new Intl.NumberFormat('en');
  const size = () => { $('#size').textContent = nf.format([...text.value].length) + ' characters'; };
  const state = () => { const has = !!out.value; $('#copy').disabled = $('#use').disabled = !has; $('#again').disabled = !last; $('#undo').disabled = !past.length; };
  text.addEventListener('input', size); out.addEventListener('input', state);
  const put = v => { past.push(text.value); if (past.length > 20) past.shift(); text.value = v; size(); state(); };
  const show = (r, name) => {
    bad.textContent = ''; $('#rname').textContent = name;
    const link = r.kind === 'link';
    out.hidden = link; $('#link').hidden = !link; out.value = r.output;
    if (link) { $('#host').textContent = r.host || 'your mail program'; $('#addr').textContent = r.output; $('#open').href = /^(https?:|mailto:)/i.test(r.output) ? r.output : '#'; }
    const t = $('#trace'); t.replaceChildren(...(r.steps || []).map(s => { const l = document.createElement('li'); l.textContent = `${s.label}, ${nf.format(s.size)} characters, ${s.millis} ms`; return l; })); t.hidden = !(r.steps && r.steps.length > 1);
    const d = $('#diff'); $('#changes').hidden = !r.diff;
    d.replaceChildren(...(r.diff || []).map(p => { const e = document.createElement(p.k === '-' ? 'del' : p.k === '+' ? 'ins' : 'span'); e.textContent = p.t; return e; }));
    said.textContent = link ? 'The link is ready. Look at the address before you open it.' : r.output ? `${name} is done: ${nf.format([...r.output].length)} characters.` : `${name} is done. The result is empty.`;
    state();
    if (link) $('#open').focus(); else if (r.cursor >= 0) { out.focus(); out.setSelectionRange(r.cursor, r.cursor); } else if (r.output) $('#copy').focus();
  };
  const post = async (url, data) => {
    if (busy) busy.abort();
    const mine = busy = new AbortController();
    try {
      const r = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data), signal: mine.signal });
      if (r.redirected || !(r.headers.get('Content-Type') || '').includes('json')) return { error: r.status === 413 ? 'The text is larger than 1 MB.' : 'You were signed out. Open the app in another tab, sign in, and try again. Your text is still here.' };
      return await r.json();
    } catch (e) { return mine.signal.aborted ? null : { error: 'The server could not be reached. Your text is still here.' }; } finally { if (busy === mine) busy = null; }
  };
  const run = async want => {
    if (want.clip && !$('#second').value.trim()) { $('#more').open = true; bad.textContent = `${want.name} needs a second text. Paste it into the field below your text, then press Try again.`; last = want; state(); $('#second').focus(); return; }
    const [a, b] = marked || [text.selectionStart, text.selectionEnd]; marked = null;
    const part = a !== b ? text.value.slice(a, b) : text.value; // a marked part goes alone
    last = want; bad.textContent = ''; said.textContent = `${want.name} is working…`; document.body.classList.add('working1');
    const quick = want.kind === 'calc' || want.kind === 'ask';
    const r = quick ? await post('/app/quick', { what: want.kind, text: want.name }) : await post('/app/run/' + want.id, { text: part, clipboard: $('#second').value, args: want.args || {} });
    document.body.classList.remove('working1');
    if (!r) return;
    if (r.error) { said.textContent = ''; bad.textContent = r.error; state(); text.focus(); return; }
    last = { ...want, a, b, whole: text.value }; show(r, r.name || want.name);
  };
  // a dialog that closes reports no marked part for a moment, so the palette asks before it opens
  window.bench = { run, mark: () => { marked = [text.selectionStart, text.selectionEnd]; } };
  $('#copy').onclick = async () => { try { await navigator.clipboard.writeText(out.value); said.textContent = 'Copied.'; } catch { out.focus(); out.select(); said.textContent = document.execCommand('copy') ? 'Copied.' : 'The browser did not allow it. The result is marked, press Ctrl C.'; } };
  $('#use').onclick = () => {
    // a marked part is replaced in place, as long as the text around it is still the same
    const l = last; if (l && l.a !== l.b && l.whole === text.value) put(text.value.slice(0, l.a) + out.value + text.value.slice(l.b)); else put(out.value);
    said.textContent = 'The result is your text now. Undo brings the old one back.'; text.focus();
  };
  $('#undo').onclick = () => { if (past.length) { text.value = past.pop(); size(); state(); said.textContent = 'The text before is back.'; text.focus(); } };
  $('#clear').onclick = () => { if (text.value) put(''); text.focus(); };
  $('#again').onclick = () => { marked = null; if (last) run(last); };
  $('#paste').onclick = async () => { try { const v = await navigator.clipboard.readText(); if (!v) throw 0; put(v); said.textContent = 'Pasted.'; text.focus(); } catch { text.focus(); said.textContent = 'The browser did not hand over the clipboard. Press Ctrl V in the text field.'; } };
  document.querySelectorAll('[data-item]').forEach(b => b.onclick = () => window.palette.start(+b.dataset.item));
  addEventListener('keydown', e => { if (e.isComposing || e.keyCode === 229) return; if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && last && !document.querySelector('dialog[open]')) { e.preventDefault(); marked = null; run(last); } });
  if (matchMedia('(pointer:coarse)').matches) text.placeholder = 'Paste or write a text. Then tap a command above.';
  size(); state();
  let want = null;
  try { want = JSON.parse(sessionStorage.getItem('tabstop')); sessionStorage.removeItem('tabstop'); } catch { }
  if (want) { if (typeof want.text === 'string') { text.value = want.text; size(); } if (want.kind) run(want); } else if (!matchMedia('(pointer:coarse)').matches) text.focus();
})();
