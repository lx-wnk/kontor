/* ---------- Render loop: keep focus, caret and scroll across re-renders ---------- */
let retFk = null, lastDlgKey = '', toastTimer = null, toastUndo = null, ksToEnd = false;
const resetScroll = new Set();

const fkOf = el => {
  if (!el || el === document.body || !el.dataset) return null;
  if (el.id) return `[id="${el.id}"]`;
  if (el.dataset.fk) return `[data-fk="${el.dataset.fk}"]`;
  if (el.dataset.act) return `[data-act="${el.dataset.act}"]` + (el.dataset.arg === undefined ? ':not([data-arg])' : `[data-arg="${el.dataset.arg}"]`);
  return null;
};
const refocus = fk => { const el = fk && document.querySelector(fk); if (el && !el.closest('[inert]')) { el.focus({ preventScroll: true }); return true; } return false; };
const dlgKey = () => state.settings.open ? 'settings' : state.dialog ? state.dialog.type : '';
const focusDialog = () => {
  const d = $('#layer .k-dialog'); if (!d) return;
  (d.querySelector('[data-autofocus]:not([disabled])') || d.querySelector('input, select, textarea, button:not([disabled])') || d).focus({ preventScroll: true });
};

let rendering = false;
function render() {
  /* Removing a focused field fires blur and change; a handler may call render() again, so queue it. */
  if (rendering) { queueMicrotask(render); return; }
  rendering = true;
  try { renderNow(); } finally { rendering = false; }
}
function renderNow() {
  const act = document.activeElement, fk = fkOf(act);
  const caret = act && typeof act.selectionStart === 'number' ? [act.selectionStart, act.selectionEnd] : null;
  const keep = {}; $$('[data-sk]').forEach(e => { keep[e.dataset.sk] = e.scrollTop; });
  const paneTop = $('#pane').scrollTop;

  applyTheme();
  $('#app').classList.toggle('is-rail', isRail());
  $('#app').classList.toggle('has-dock', state.ks.open);
  renderSidebar(); renderTopbar(); renderPane(); renderDock(); renderStatus(); renderLayer();
  $('#app').inert = !!(state.settings.open || state.dialog);

  if (!resetScroll.has('pane')) $('#pane').scrollTop = paneTop;
  $$('[data-sk]').forEach(e => { if (keep[e.dataset.sk] != null && !resetScroll.has(e.dataset.sk)) e.scrollTop = keep[e.dataset.sk]; });
  resetScroll.clear();
  if (ksToEnd) { const m = $('.ks__msgs'); if (m) m.scrollTop = m.scrollHeight; ksToEnd = false; }

  if (fk && refocus(fk) && caret) { try { document.activeElement.setSelectionRange(caret[0], caret[1]); } catch (_) { /* not a text input */ } }
  const key = dlgKey();
  if (key && key !== lastDlgKey) { $('#layer .scrim').classList.add('is-entering'); focusDialog(); }
  else if (!key && lastDlgKey && !refocus(retFk)) { /* opener is gone */ }
  lastDlgKey = key;
  renderMenu(); renderNotes(); syncSub();
}

/* ---------- Toast, tooltip, menu ---------- */
function toast(text, undo) {
  toastUndo = undo || null;
  $('#toast').innerHTML = `<div class="toast is-new"><span>${esc(text)}</span>${undo ? '<button class="k-btn k-btn--ghost k-btn--sm" data-act="toast-undo">Undo</button>' : ''}<button class="k-btn k-btn--ghost k-btn--icon k-btn--sm" data-act="toast-close" aria-label="Dismiss">${ic('x')}</button></div>`;
  clearTimeout(toastTimer); toastTimer = setTimeout(() => { $('#toast').innerHTML = ''; }, 5000);
}
const hideTip = () => { $('#tip').hidden = true; };
const showTip = el => {
  const tip = $('#tip'), side = el.closest('#sidebar');
  if (side ? !isRail() : (el.querySelector('.tb-lbl') && getComputedStyle(el.querySelector('.tb-lbl')).display !== 'none')) return hideTip();
  tip.textContent = el.dataset.tip; tip.hidden = false;
  const r = el.getBoundingClientRect(), t = tip.getBoundingClientRect();
  tip.style.left = (side ? r.right + 8 : Math.max(8, Math.min(innerWidth - t.width - 8, r.left + r.width / 2 - t.width / 2))) + 'px';
  tip.style.top = (side ? r.top + (r.height - t.height) / 2 : r.bottom + 8) + 'px';
};

const placeMenu = () => {
  const m = $('#menu .menu'); if (!m) return;
  const b = document.querySelector(`[data-act="gh-menu"][data-arg="${state.menu}"]`); if (!b) return;
  const r = b.getBoundingClientRect(), w = m.offsetWidth, h = m.offsetHeight;
  m.style.left = Math.max(8, Math.min(innerWidth - w - 8, r.right - w)) + 'px';
  m.style.top = (r.bottom + 4 + h > innerHeight - 8 ? r.top - h - 4 : r.bottom + 4) + 'px';
};
function renderMenu() {
  const M = $('#menu'), i = state.menu && GH.find(x => x.id === state.menu);
  if (!i || !document.querySelector(`[data-act="gh-menu"][data-arg="${state.menu}"]`)) { state.menu = null; M.innerHTML = ''; return; }
  const had = M.firstChild;
  if (had) { placeMenu(); return; }
  M.innerHTML = `<div class="menu" role="menu" aria-label="Actions for ${esc(i.repo)}#${i.n}">
    <button class="menu__item" role="menuitem" data-act="ext" data-arg="github.com/${esc(i.repo)}/${i.type === 'pr' ? 'pull' : 'issues'}/${i.n}">${ic('ext')}Open on GitHub</button>
    <button class="menu__item" role="menuitem" data-act="gh-exclude" data-arg="${esc(i.repo)}">${ic('x')}Exclude ${esc(i.repo)}</button></div>`;
  placeMenu();
}

/* ---------- Sparring notes ---------- */
const notesKey = () => state.settings.open ? 'prefs-' + state.settings.section : state.dialog ? null : state.route;
const notesList = () => { const key = notesKey(); return key ? [...(NOTES[key] || []), ...(state.ks.open && !key.startsWith('prefs-') ? NOTES.dock : [])] : []; };
function renderNotes() {
  const L = $('#notes'), list = notesList();
  if (!state.notes || !list.length) { L.innerHTML = ''; $('#notepop').innerHTML = ''; return; }
  L.innerHTML = list.map((n, i) => `<button class="nm" data-act="note" data-arg="${i}" aria-label="Note ${i + 1}" aria-expanded="${state.openNote === i}" hidden>${i + 1}</button>`).join('');
  positionNotes();
}
function positionNotes() {
  const list = notesList();
  const pop = $('#notepop');
  if (!state.notes || !list.length) { pop.innerHTML = ''; return; }
  const markers = $$('#notes .nm');
  markers.forEach((b, i) => {
    const n = list[i], el = document.querySelector(n.sel);
    let vis = !!el;
    let r = null;
    if (el) {
      r = el.getBoundingClientRect(); vis = r.width > 0 && r.height > 0;
      const clip = el.closest('[data-sk]') || el.closest('#pane');
      if (vis && clip) { const c = clip.getBoundingClientRect(); vis = r.bottom > c.top + 16 && r.top < c.bottom - 16 && r.right > c.left && r.left < c.right; }
    }
    b.hidden = !vis;
    if (!vis) return;
    const x = n.at === 'tl' ? r.left + 2 : n.at === 'r' ? r.right + 8 : r.right - 2;
    const y = n.at === 'r' ? r.top + r.height / 2 : r.top + 2;
    b.style.left = Math.max(2, Math.min(innerWidth - 22, x - 10)) + 'px';
    b.style.top = Math.max(2, Math.min(innerHeight - 22, y - 10)) + 'px';
  });
  const i = state.openNote, mk = i != null ? markers[i] : null;
  if (!mk || mk.hidden) { pop.innerHTML = ''; return; }
  if (!pop.firstChild) pop.innerHTML = `<div class="notepop" role="dialog" aria-label="Note ${i + 1}"><div class="label muted">Note ${i + 1} of ${list.length}</div><p class="body">${esc(list[i].text)}</p></div>`;
  const p = pop.firstChild, r = mk.getBoundingClientRect();
  p.style.left = Math.max(8, Math.min(innerWidth - p.offsetWidth - 8, r.right - p.offsetWidth)) + 'px';
  p.style.top = (r.bottom + 8 + p.offsetHeight > innerHeight - 8 ? r.top - 8 - p.offsetHeight : r.bottom + 8) + 'px';
}

/* ---------- Navigation and dialogs ---------- */
function go(r) { if (location.hash === '#' + r) render(); else location.hash = r; }
function openDialog(type) {
  if (state.settings.open) return;
  if (!state.dialog) retFk = fkOf(document.activeElement);
  const d = { type };
  if (type === 'new-agent') d.f = { project: 'kontor', spawner: SPAWNERS[0], where: 'mac', prompt: '' };
  else if (FORMS[type]) d.f = FORMS[type].init();
  else if (type === 'palette') d.q = '';
  state.dialog = d; render();
}
function openSettings(sec) {
  if (!state.settings.open) retFk = fkOf(document.activeElement);
  state.dialog = null; state.settings = { open: true, section: sec }; resetScroll.add('settings-pane'); render();
}
function closeDialog() {
  state.dialog = null; state.settings.open = false;
  if (location.hash.startsWith('#prefs-')) history.replaceState(null, '', '#' + state.route);
  render();
}
function onHash() {
  const h = location.hash.slice(1);
  if (h.startsWith('prefs-') && SECTIONS.some(s => s.id === h.slice(6))) { if (!state.settings.open) retFk = null; state.dialog = null; state.settings = { open: true, section: h.slice(6) }; render(); return; }
  const r = ROUTES[h] || state.pages.some(p => p.r === h) ? h : 'zentrale';
  if (r !== state.route) { ['pane', 'fleet-list', 'detail', 'board'].forEach(k => resetScroll.add(k)); state.menu = null; state.openNote = null; }
  state.route = r; state.settings.open = false; state.dialog = null;
  render();
}

function resolve(id, text) {
  state.resolved[id] = true;
  if (state.answer.for === id) state.answer = { for: null, choice: null, text: '' };
  toast(text, () => { delete state.resolved[id]; render(); });
  render();
}
function ksOpen(open, focus = true) {
  state.ks.open = open; ksToEnd = open; render();
  if (open && focus) { const i = $('#ks-input'); i.focus(); i.setSelectionRange(i.value.length, i.value.length); }
  else if (!open) refocus('[data-fk="ks-toggle"]');
}
function ksAttach(c, draft) {
  if (!state.ks.ctx.some(x => x.type === c.type && x.id === c.id)) state.ks.ctx.push(c);
  if (!state.ks.draft.trim()) state.ks.draft = draft;
  ksOpen(true);
}
function ksSend(text) {
  const k = state.ks;
  if (!text.trim() || k.busy) return;
  const ctx = [...k.ctx];
  k.msgs.push({ who: 'user', text: text.trim(), ctx }); k.draft = ''; k.busy = true; ksToEnd = true; render();
  setTimeout(() => { k.msgs.push(ksReply(text.trim(), ctx)); k.busy = false; ksToEnd = true; render(); }, 600);
}
const busyFor = (key, ms, done) => { state.busy[key] = true; render(); setTimeout(() => { delete state.busy[key]; done(); render(); }, ms); };
const without = (list, repo) => list.split(',').map(s => s.trim()).filter(s => s && s !== repo).join(', ');

const ACT = {
  rail() { state.rail = !state.rail; render(); },
  notes() { state.notes = !state.notes; state.openNote = null; render(); },
  note(i) { state.openNote = state.openNote === +i ? null : +i; $('#notepop').innerHTML = ''; renderNotes(); },
  dlg(type) { openDialog(type); },
  close() { closeDialog(); },
  settings(sec) { openSettings(sec || 'general'); },
  section(id) { state.settings.section = id; subPin = null; resetScroll.add('settings-pane'); render(); },
  sub(id) {
    const pane = $('#set-pane'), g = document.getElementById(id); if (!pane || !g) return;
    const jump = $('.set-jump', pane), jh = jump ? jump.offsetHeight : 0;
    subPin = id;
    const reduce = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
    pane.scrollTo({ top: pane.scrollTop + g.getBoundingClientRect().top - pane.getBoundingClientRect().top - jh - 8, behavior: reduce ? 'auto' : 'smooth' });
    syncSub();
  },
  theme(id) { state.theme = id; render(); },
  palette(id) { state.palette = id; render(); },

  'ks-toggle'() { ksOpen(!state.ks.open); },
  'ks-send'() { ksSend(state.ks.draft); },
  'ks-ask'(text) { ksOpen(true, false); ksSend(text); },
  'ks-send-z'() { const v = (state.ks.zdraft || '').trim(); if (!v) { $('#ksz-input').focus(); return; } state.ks.zdraft = ''; ksOpen(true, false); ksSend(v); },
  'ks-note'(id) { ksAttach({ type: 'note', id }, 'Add that '); },
  'ks-agent'(id) { ksAttach({ type: 'agent', id }, ''); },
  'ks-new-note'() { state.ks.ctx = []; state.ks.draft = 'Write a new note about '; ksOpen(true); },
  'ks-unctx'(i) { state.ks.ctx.splice(+i, 1); render(); $('#ks-input').focus(); },
  'ks-do'(i) {
    const c = state.ks.msgs[+i].card;
    if (c.type === 'stop') { c.ids.forEach(id => { state.ov[id] = 'idle'; }); toast(`Stopped ${c.ids.length} ${c.ids.length === 1 ? 'agent' : 'agents'}.`); }
    if (c.type === 'diff') { state.khEdits[c.note] = [...(state.khEdits[c.note] || []), ...c.add]; toast(`Updated “${noteById(c.note).title}” in your vault.`); }
    c.done = 'applied'; render();
  },
  'ks-skip'(i) { state.ks.msgs[+i].card.done = 'skipped'; render(); },
  'open-note'(id) { const n = noteById(id); state.kh.sel = id; if (state.kh.folder !== 'all' && state.kh.folder !== n.folder) state.kh.folder = 'all'; state.kh.q = ''; resetScroll.add('kh-note'); if (state.route !== 'knowhow') go('knowhow'); else render(); },
  'kh-folder'(id) { state.kh.folder = id; render(); },
  tgl(k) { state.prefs[k] = !state.prefs[k]; render(); },
  save() { const s = state.settings.section; SECTION_KEYS[s].forEach(k => { state.saved[k] = state.prefs[k]; }); toast(`${SECTIONS.find(x => x.id === s).label} settings saved.`); render(); },
  discard() { SECTION_KEYS[state.settings.section].forEach(k => { state.prefs[k] = state.saved[k]; }); render(); },
  'check-update'() { busyFor('check-update', 900, () => toast('Kontor 0.3.0 is the latest version.')); },
  reinstall() { busyFor('reinstall', 1000, () => toast('Reinstalled 2 hooks in ~/.claude/settings.json.')); },
  restart() { busyFor('restart', 1400, () => toast(`Server restarted on 127.0.0.1:${state.saved.port}.`)); },
  'run-setup'() { state.wiz = { step: 2, results: { 1: defaults().wiz.results[1] }, copied: false, checking: false }; state.settings.open = false; go('setup'); },
  'new-key'() { state.keys.push({ id: 'k' + Date.now(), name: `Key ${state.keys.length + 1}`, role: 'viewer', created: 'Today' }); state.newKey = 'kt_live_9f2a6c41d0b7e3a8'; render(); },
  revoke(id) { state.keys = state.keys.filter(k => k.id !== id); state.newKey = null; toast('Revoked the key. Clients that use it stop working.'); render(); },
  'rm-grant'(id) { state.grants = state.grants.filter(g => g.id !== id); render(); },
  'rm-perm'(id) { const p = state.perms.find(x => x.id === id); state.perms = state.perms.filter(x => x.id !== id); toast(`Reset saved permissions for ${p.project}.`); render(); },
  'rm-remote'(id) { state.remotes = state.remotes.filter(x => x.id !== id); toast('Revoked the device. It has to pair again.'); render(); },

  'fleet-filter'(id) { state.fleet.filter = id; render(); },
  'open-agent'(id) { state.fleet.sel = id; resetScroll.add('detail'); if (state.route !== 'fleet') { state.fleet.filter = 'all'; go('fleet'); } else render(); },
  'close-agent'() { state.fleet.sel = null; render(); },
  allow(id) { resolve(id, 'Allowed. kontor · fix/hooks-install continues.'); },
  deny(id) { resolve(id, 'Denied. The agent was told to find another way.'); },
  'answer-toggle'(id) { state.answer = state.answer.for === id ? { for: null, choice: null, text: '' } : { for: id, choice: null, text: '' }; render(); if (state.answer.for) { const i = $('#answer-text'); if (i) i.focus(); } },
  'answer-pick'(o) { state.answer.choice = state.answer.choice === o ? null : o; render(); },
  'answer-send'(id) { const a = state.answer, v = a.text.trim() || a.choice; resolve(id, `Sent “${v}” to ops-scripts · rotate certs on your iPhone.`); },
  'plan-approve'() { state.dialog = null; resolve('n-plan', 'Plan approved. Settings IA moved to In progress.'); },
  'plan-changes'() { state.dialog = null; toast('Sent your change request to the planning agent.'); render(); },
  stop(id) { state.ov[id] = 'idle'; toast('Stopped the agent. Its work so far is kept.', () => { delete state.ov[id]; render(); }); render(); },
  resume(id) { state.ov[id] = 'working'; toast('Resumed the session.'); render(); },
  'na-where'(w) { state.dialog.f.where = w; render(); },
  'na-start'() {
    const f = state.dialog.f, p = f.prompt.trim(), cloud = f.where === 'cloud', ollama = f.spawner.startsWith('Ollama');
    const title = p.length > 34 ? p.slice(0, 33).trimEnd() + '…' : p;
    const where = cloud ? (f.spawner.includes('work') ? 'Cloud · work account' : 'Cloud · personal') : ollama ? 'Ollama · qwen3' : 'This Mac';
    const a = { id: 'new' + Date.now(), project: f.project, title, kind: cloud ? 'cloud' : 'mac', where, st: 'working', doing: 'Reading your prompt', cost: 0, model: ollama ? 'qwen3:32b' : 'Sonnet 5.5', age: 'just now' };
    state.started.unshift(a); state.dialog = null; state.fleet.filter = 'all'; state.fleet.sel = a.id; resetScroll.add('detail');
    toast(`Started ${f.project} · ${title} on ${where}.`); go('fleet');
  },
  'form-submit'() {
    const d = state.dialog, F = FORMS[d.type], err = F.check ? F.check(d.f) : '';
    if (err) { d.error = err; render(); return; }
    F.ok(d.f); state.dialog = null; render();
  },
  pal(id) {
    const p = PALETTE.find(x => x.id === id); state.dialog = null;
    if (p.go) { go(p.go); } else if (p.dlg) { openDialog(p.dlg); } else if (p.settings) { openSettings(p.settings); } else if (p.ks) { ksOpen(true); }
  },

  'gh-filter'(id) { state.gh.filter = id; render(); },
  'gh-menu'(id) { state.menu = state.menu === id ? null : id; $('#menu').innerHTML = ''; render(); const m = $('#menu .menu__item'); if (m && state.menu) m.focus(); },
  'gh-exclude'(repo) {
    const before = ghItems().length;
    state.menu = null; $('#menu').innerHTML = '';
    const add = s => (s.trim() ? s.trim().replace(/,$/, '') + ', ' : '') + repo;
    state.saved.ghExclude = add(state.saved.ghExclude); state.prefs.ghExclude = add(state.prefs.ghExclude);
    const hidden = before - ghItems().length;
    toast(`Excluded ${repo}. ${hidden} ${hidden === 1 ? 'row' : 'rows'} hidden.`, () => { state.saved.ghExclude = without(state.saved.ghExclude, repo); state.prefs.ghExclude = without(state.prefs.ghExclude, repo); render(); });
    render();
  },
  refresh() { state.gh.busy = true; render(); setTimeout(() => { state.gh.busy = false; toast(`Checked ${ghTracked()} repositories. Everything is up to date.`); render(); }, 900); },
  'run-now'(id) { state.running[id] = true; render(); setTimeout(() => { delete state.running[id]; state.ran[id] = true; toast('Run finished. It succeeded.'); render(); }, 1800); },
  ext(url) { toast(`Opens ${url} in your browser.`); },
  stub(text) { toast(text); },
  'toast-undo'() { const u = toastUndo; $('#toast').innerHTML = ''; if (u) u(); },
  'toast-close'() { $('#toast').innerHTML = ''; },

  'wiz-copy'() {
    try { navigator.clipboard.writeText(CMD).catch(() => {}); } catch (_) { /* clipboard blocked in the frame */ }
    state.wiz.copied = true; render(); setTimeout(() => { state.wiz.copied = false; render(); }, 1500);
  },
  'wiz-connect'() {
    const w = state.wiz; w.checking = true; render();
    setTimeout(() => { w.checking = false; w.results[2] = 'Connected. Kontor answers at http://127.0.0.1:13120/mcp'; w.step = 3; render(); }, 1000);
  },
  'wiz-next'(text) { const w = state.wiz; w.results[w.step] = text; w.step += 1; render(); },
  'wiz-back'() { const w = state.wiz; w.step = Math.max(2, w.step - 1); delete w.results[w.step]; render(); },
  'wiz-done'() { /* the link navigates */ },
};

/* ---------- Events ---------- */
document.addEventListener('click', e => {
  const t = e.target;
  if (t.matches && t.matches('[data-scrim]')) { closeDialog(); return; }
  if (state.menu && !t.closest('.menu') && !t.closest('[data-act="gh-menu"]')) { state.menu = null; renderMenu(); }
  if (state.openNote != null && !t.closest('.nm') && !t.closest('.notepop')) { state.openNote = null; $('#notepop').innerHTML = ''; renderNotes(); }
  const el = t.closest('[data-act]');
  if (!el || el.disabled || !ACT[el.dataset.act]) return;
  ACT[el.dataset.act](el.dataset.arg, el, e);
});

const refreshDirty = () => {
  const n = dirtyKeys(state.settings.section).length;
  const s = $('#save-btn'), d = $('#discard-btn'), note = $('#dirty-note');
  if (s) s.disabled = !n; if (d) d.disabled = !n; if (note) note.textContent = dirtyNote();
  $$('[data-dirty]').forEach(x => { x.hidden = !dirtyKeys(x.dataset.dirty).length; });
};
const submitState = () => { const d = state.dialog, b = $('#form-submit'); if (!d || !b) return; b.disabled = d.type === 'new-agent' ? !d.f.prompt.trim() : !d.f[FORMS[d.type].first].trim(); };
document.addEventListener('input', e => {
  const t = e.target, f = t.dataset && t.dataset.form;
  if (t.dataset && t.dataset.pref && t.tagName !== 'SELECT') { state.prefs[t.dataset.pref] = t.value; refreshDirty(); }
  else if (f === 'answer') { state.answer.text = t.value; $('#answer-send').disabled = !(state.answer.choice || t.value.trim()); }
  else if (f === 'ks') { state.ks.draft = t.value; $('#ks-send').disabled = !t.value.trim() || state.ks.busy; }
  else if (f === 'ksz') { state.ks.zdraft = t.value; }
  else if (f === 'kh') { state.kh.q = t.value; $('#kh-rows').innerHTML = khRows(khList()); }
  else if (f === 'hist') { state.hist.q = t.value; $('#hist-body').innerHTML = histRows(); }
  else if (f === 'dlgf' && t.tagName !== 'SELECT' && state.dialog) { state.dialog.f[t.dataset.k] = t.value; state.dialog.error = ''; submitState(); }
  else if (f === 'na' && t.tagName !== 'SELECT' && state.dialog) { state.dialog.f[t.dataset.k] = t.value; submitState(); }
  else if (f === 'pal' && state.dialog) { state.dialog.q = t.value; $('#pal-list').innerHTML = paletteList(); }
});
document.addEventListener('change', e => {
  const t = e.target, f = t.dataset && t.dataset.form;
  if (t.tagName !== 'SELECT') return;
  if (t.dataset && t.dataset.pref && t.tagName === 'SELECT') { state.prefs[t.dataset.pref] = t.value; if (t.dataset.pref === 'ghSource') render(); else refreshDirty(); }
  else if (f === 'ins-project') { state.ins.project = t.value; render(); }
  else if (f === 'dlgf' && state.dialog) state.dialog.f[t.dataset.k] = t.value;
  else if (f === 'na' && state.dialog) { state.dialog.f[t.dataset.k] = t.value; if (t.dataset.k === 'spawner' && t.value.startsWith('Ollama')) state.dialog.f.where = 'mac'; render(); }
});
document.addEventListener('toggle', e => { const d = e.target; if (d.dataset && d.dataset.d) state.open[d.dataset.d] = d.open; }, true);

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex="-1"])';
document.addEventListener('keydown', e => {
  const modal = state.settings.open || state.dialog;
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault();
    if (state.dialog && state.dialog.type === 'palette') closeDialog(); else if (!modal) openDialog('palette');
    return;
  }
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'j') { e.preventDefault(); if (!modal) ksOpen(!state.ks.open); return; }
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.target.id === 'ks-input') { e.preventDefault(); ksSend(state.ks.draft); return; }
  if (e.key === 'Enter' && e.target.id === 'ksz-input') { e.preventDefault(); ACT['ks-send-z'](); return; }
  if (e.key === 'Escape' && !modal && state.openNote == null && state.ks.open && e.target.closest && e.target.closest('#dock')) { ksOpen(false); return; }
  if (e.key === 'Escape') {
    if (state.openNote != null) { state.openNote = null; $('#notepop').innerHTML = ''; renderNotes(); return; }
    if (state.menu) { const fk = `[data-act="gh-menu"][data-arg="${state.menu}"]`; state.menu = null; $('#menu').innerHTML = ''; render(); refocus(fk); return; }
    if (modal) { closeDialog(); return; }
    return;
  }
  const menu = $('#menu .menu');
  if (menu && (e.key === 'ArrowDown' || e.key === 'ArrowUp') && menu.contains(document.activeElement)) {
    e.preventDefault(); const items = $$('[role="menuitem"]', menu), i = items.indexOf(document.activeElement);
    items[(i + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length].focus(); return;
  }
  const dlgEl = $('#layer .k-dialog');
  if (dlgEl && e.key === 'Tab') {
    const f = $$(FOCUSABLE, dlgEl).filter(x => x.offsetParent !== null);
    if (!f.length) return;
    const first = f[0], last = f[f.length - 1];
    if (e.shiftKey && (document.activeElement === first || !dlgEl.contains(document.activeElement))) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
    return;
  }
  if (state.dialog && state.dialog.type === 'palette' && ['ArrowDown', 'ArrowUp', 'Enter'].includes(e.key)) {
    const items = $$('.pal__item'), i = items.indexOf(document.activeElement);
    if (e.key === 'Enter') { if (i < 0 && items[0]) { e.preventDefault(); items[0].click(); } return; }
    e.preventDefault(); if (!items.length) return;
    (items[i < 0 ? 0 : (i + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length]).focus(); return;
  }
  if (e.key === 'Enter' && state.dialog && e.target.matches && e.target.matches('.dlg input')) {
    const b = $('#form-submit'); if (b && !b.disabled) { e.preventDefault(); b.click(); }
  }
});

document.addEventListener('mouseover', e => { const t = e.target.closest && e.target.closest('[data-tip]'); if (t) showTip(t); });
document.addEventListener('mouseout', e => { if (e.target.closest && e.target.closest('[data-tip]')) hideTip(); });
document.addEventListener('focusin', e => { const t = e.target.closest && e.target.closest('[data-tip]'); if (t) showTip(t); else hideTip(); });
document.addEventListener('focusout', hideTip);
document.addEventListener('scroll', () => { positionNotes(); placeMenu(); syncSub(); }, true);
window.addEventListener('resize', () => { positionNotes(); placeMenu(); });

/* ---------- Boot ---------- */
const start = data => {
  state = Object.assign(defaults(), data || {});
  state.menu = null;
  window.claude?.hot?.snapshot?.(() => state);
  const host = document.documentElement.getAttribute('data-theme');
  if (!(data && data.theme) && (host === 'light' || host === 'dark')) state.theme = host;
  if (forcedRail.addEventListener) forcedRail.addEventListener('change', render);
  if (lightQuery && lightQuery.addEventListener) lightQuery.addEventListener('change', () => { if (state.theme === 'system') render(); });
  window.addEventListener('hashchange', onHash);
  onHash();
};
window.claude?.hot?.ready ? window.claude.hot.ready(start) : start(window.claude?.hot?.data ?? {});
