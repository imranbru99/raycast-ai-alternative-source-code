(() => {
  const $ = s => document.querySelector(s), form = $('#editor'), kind = form.dataset.kind, body = form.elements.body, ops = JSON.parse($('#ops').textContent), el = (t, p = {}, ...c) => { const e = Object.assign(document.createElement(t), p); e.append(...c); return e; };
  let steps = [], field = kind === 'command' ? null : body;
  if (kind === 'command') {
    try { steps = JSON.parse(body.value); if (!Array.isArray(steps)) throw 0; } catch { steps = null; }
  }
  const opOf = k => ops.find(o => o.key === k) || ops[0];
  const save = () => { body.value = JSON.stringify(steps); };
  const draw = (focus) => {
    const root = $('#steps');
    root.replaceChildren(...steps.map((st, i) => {
      const op = opOf(st.op); st.op = op.key; st.set ||= {};
      const box = el('fieldset', { className: 'stepbox' }), pick = el('select');
      ops.forEach(o => pick.append(new Option(o.label, o.key, false, o.key === op.key)));
      pick.setAttribute('aria-label', `Step ${i + 1}: what to do`); pick.dataset.pick = i;
      pick.onchange = () => { steps[i] = { op: pick.value, set: {} }; save(); draw(`[data-pick="${i}"]`); };
      const b = (label, text, on, key, off) => { const x = el('button', { type: 'button', className: 'btn small ghost', textContent: text, disabled: off, onclick: on }); x.setAttribute('aria-label', `${label} step ${i + 1}`); x.dataset[key] = i; return x; };
      const move = d => () => { [steps[i], steps[i + d]] = [steps[i + d], steps[i]]; save(); draw(`[data-pick="${i + d}"]`); };
      box.append(el('legend', { textContent: `Step ${i + 1}` }), el('div', { className: 'row' }, pick, b('Move up', '↑', move(-1), 'up', i === 0), b('Move down', '↓', move(1), 'down', i === steps.length - 1), b('Remove', 'Remove', () => { steps.splice(i, 1); save(); draw(steps.length ? `[data-pick="${Math.max(0, i - 1)}"]` : '#addstep'); }, 'del')), el('p', { className: 'note', textContent: op.help }));
      (op.params || []).forEach(p => {
        const v = st.set[p.name] ?? p.default, l = el('label', {}, p.label);
        let f;
        if (p.type === 'select') { f = el('select'); p.options.forEach(([k, t]) => f.append(new Option(t, k, false, k === v))); }
        else { f = el(p.type === 'area' ? 'textarea' : 'input', { value: v, placeholder: p.hint || '' }); if (p.type === 'area') f.rows = 5; if (p.name === 'voice') f.setAttribute('list', 'presets'); if (p.fill) f.onfocus = () => { field = f; }; }
        st.set[p.name] = v; f.dataset.param = p.name;
        f.oninput = f.onchange = () => { st.set[p.name] = f.value; save(); };
        l.append(f); box.append(l);
      });
      return box;
    }), el('button', { type: 'button', id: 'addstep', className: 'btn ghost', textContent: 'Add a step', disabled: steps.length >= 12, onclick: () => { steps.push({ op: 'tidy', set: {} }); save(); draw(`[data-pick="${steps.length - 1}"]`); } }));
    field = null; save();
    const f = focus && $(focus); if (f) f.focus();
  };
  if (steps && kind === 'command') { $('#raw').hidden = true; draw(); }
  const ins = $('#ins'); ins.hidden = false;
  const kinds = { command: ['{selection}', '{text}', '{clipboard}', '{argument name="tone" options="calm, brief"}', '{date}'], snippet: ['{argument name="who"}', '{date}', '{selection}', '{name}', '{cursor}'], link: ['{argument name="words"}', '{selection}', '{date}'] }[kind];
  kinds.forEach(t => { const b = el('button', { type: 'button', textContent: t }); b.onclick = () => { const f = field && field.isConnected ? field : null; if (!f) { say.textContent = 'Put the cursor into a field that takes text first.'; return; } say.textContent = ''; f.focus(); f.setRangeText(t, f.selectionStart, f.selectionEnd, 'end'); f.dispatchEvent(new Event('input', { bubbles: true })); }; ins.append(b); });
  const say = el('small'); say.setAttribute('role', 'status'); ins.append(say);
  $('#try').hidden = false;
  $('#trygo').onclick = async () => {
    const bad = $('#trybad'), known = $('#tryargs'), args = known.children.length ? window.argValues(known) : null; bad.textContent = '';
    let d;
    try { const r = await fetch('/app/try', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ kind, body: body.value, text: $('#trytext').value, clipboard: '', args }) }); d = await r.json(); } catch { bad.textContent = 'The server could not be reached.'; return; }
    if (d.args) { known.replaceChildren(...window.argFields(d.args, {})); known.querySelector('[data-arg]').focus(); return; }
    if (d.error) { if (/no place called|must be given|needs a value|does not ask/i.test(d.error)) known.replaceChildren(); bad.textContent = d.error; return; }
    $('#tryres').hidden = false; $('#tryout').value = d.output;
  };
  let dirty = false; form.addEventListener('input', () => { dirty = true; $('#tryargs').replaceChildren(); }); form.addEventListener('submit', () => { dirty = false; });
  addEventListener('beforeunload', e => { if (dirty) e.preventDefault(); });
  const top = $('#top'); if (top) top.focus();
})();
