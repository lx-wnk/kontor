/* ---------- Kontor session: the main session, docked on every page ---------- */
const ctxIcon = c => c.type === 'note' ? 'file' : 'bot';
const ctxLabel = c => {
  if (c.type === 'note') return (noteById(c.id) || {}).title || 'Note';
  const a = agents().find(x => x.id === c.id);
  return a ? `${a.project} · ${a.title}` : 'Agent';
};
const ctxChip = c => `<span class="k-chip ks-chip">${ic(ctxIcon(c))}<span class="trunc">${esc(ctxLabel(c))}</span></span>`;

const ksNeedRow = n => {
  const done = state.resolved[n.id];
  const act = done ? `<span class="small muted row-flex">${ic('check')}Done</span>`
    : n.type === 'perm' ? btn('Deny', 'deny', n.id, 'k-btn--ghost k-btn--sm') + btn('Allow', 'allow', n.id, 'k-btn--secondary k-btn--sm')
    : btn(n.rowAction, 'open-agent', n.agent, 'k-btn--secondary k-btn--sm');
  return `<li class="ks-item"><span class="tone-signal">${ic(n.icon)}</span><span class="grow min0"><span class="body-strong trunc kh-line">${esc(n.title)}</span><span class="small muted trunc kh-line">${esc(n.where)}</span></span><span class="row-flex">${act}</span></li>`;
};
const ksDone = text => `<p class="small row-flex ks-done">${ic('checkCircle')}${esc(text)}</p>`;
const ksCard = (c, i) => {
  if (c.type === 'needs') return `<ul class="ks-card">${c.ids.map(id => ksNeedRow(NEEDS.find(n => n.id === id))).join('')}</ul>`;
  if (c.type === 'stop') return `<div class="ks-card"><ul class="ks-list">${c.ids.map(id => `<li>${ctxChip({ type: 'agent', id })}</li>`).join('')}</ul>${c.done ? ksDone(`Stopped ${c.ids.length} ${c.ids.length === 1 ? 'agent' : 'agents'}. Their work so far is kept.`) : `<div class="row-flex">${btn(`Stop ${c.ids.length === 1 ? 'it' : 'them'}`, 'ks-do', i, 'k-btn--danger k-btn--sm', 'stop')}${btn('Cancel', 'ks-skip', i, 'k-btn--ghost k-btn--sm')}</div>`}</div>`;
  if (c.type === 'start') { const a = agents().find(x => x.id === c.id); return `<div class="ks-card"><div class="ks-item">${ic('play')}<span class="grow min0 trunc">${esc(a.project)} · ${esc(a.title)}</span>${btn('Open', 'open-agent', a.id, 'k-btn--secondary k-btn--sm')}</div></div>`; }
  if (c.type === 'diff') {
    const n = noteById(c.note);
    return `<div class="ks-card"><div class="small muted row-flex">${ic('file')}<span class="trunc">${esc(n.path)}</span></div><pre class="ks-diff mono-small">${c.add.map(l => '+ ' + esc(l)).join('\n')}</pre>${c.done === 'applied' ? ksDone('Written to your vault.') : c.done === 'skipped' ? '<p class="small muted">Discarded. Nothing was written.</p>' : `<div class="row-flex">${btn('Apply to note', 'ks-do', i, 'k-btn--secondary k-btn--sm', 'check')}${btn('Discard', 'ks-skip', i, 'k-btn--ghost k-btn--sm')}${btn('View note', 'open-note', c.note, 'k-btn--ghost k-btn--sm')}</div>`}</div>`;
  }
  return '';
};
const ksMsg = (m, i) => `<li class="ks-msg ks-msg--${m.who}">
  ${m.who === 'kontor' ? `<span class="ks-av" aria-hidden="true">${ic('sparkle')}</span>` : ''}
  <div class="ks-bubble"><span class="sr-only">${m.who === 'kontor' ? 'Kontor session:' : 'You:'}</span>
    ${m.ctx && m.ctx.length ? `<div class="ks-msg__ctx">${m.ctx.map(ctxChip).join('')}</div>` : ''}
    <p class="body">${esc(m.text)}</p>${m.card ? ksCard(m.card, i) : ''}
  </div>
</li>`;

const renderDock = () => {
  const D = $('#dock'), k = state.ks;
  D.hidden = !k.open;
  if (!k.open) { D.innerHTML = ''; return; }
  D.innerHTML = `
    <div class="ks__head"><span class="ks-av" aria-hidden="true">${ic('sparkle')}</span><div class="min0 grow"><h2 class="heading">Kontor session</h2><div class="small muted trunc">Main session · sees ${agents().length} agents, pipeline, GitHub, vault</div></div><button class="k-btn k-btn--ghost k-btn--icon" data-act="ks-toggle" aria-label="Close Kontor session">${ic('x')}</button></div>
    <ol class="ks__msgs" data-sk="ks-msgs" data-note="ks-msgs" aria-live="polite">${k.msgs.map(ksMsg).join('')}${k.busy ? `<li class="ks-msg ks-msg--kontor"><span class="ks-av" aria-hidden="true">${ic('sparkle')}</span><div class="ks-bubble"><p class="body muted">Working on it…</p></div></li>` : ''}</ol>
    <div class="ks__foot">
      ${k.msgs.length < 2 ? `<div class="chips">${KS_SUGGEST.map(t => `<button class="k-chip" data-act="ks-ask" data-arg="${esc(t)}">${esc(t)}</button>`).join('')}</div>` : ''}
      <div class="ks__ctx" data-note="ks-ctx"><span class="small muted">Looking at</span><span class="k-chip ks-chip">${ic('layout')}${esc(routeInfo().title)}</span>${k.ctx.map((c, i) => `<span class="k-chip ks-chip">${ic(ctxIcon(c))}<span class="trunc">${esc(ctxLabel(c))}</span><button class="ks-x" data-act="ks-unctx" data-arg="${i}" aria-label="Remove ${esc(ctxLabel(c))}">${ic('x')}</button></span>`).join('')}</div>
      <div class="ks__input"><textarea class="k-input k-textarea" id="ks-input" data-form="ks" rows="2" placeholder="Ask, or tell your agents what to do" aria-label="Message to Kontor session">${esc(k.draft)}</textarea><button class="k-btn k-btn--primary k-btn--icon" id="ks-send" data-act="ks-send" aria-label="Send"${k.draft.trim() && !k.busy ? '' : ' disabled'}>${ic('send')}</button></div>
    </div>`;
};

/* Scripted replies: the real session is Claude; the dummy understands a handful of asks. */
const mentioned = t => PROJECT_IDS.find(p => t.includes(p));
const ksReply = (text, ctx) => {
  const t = text.toLowerCase(), note = ctx.find(c => c.type === 'note'), ag = ctx.find(c => c.type === 'agent');
  if (/^write a new note/.test(t)) {
    return { who: 'kontor', text: 'In the app I write the note into your vault and link it to the project. This click dummy keeps its eight notes, so attach one with Edit with Kontor session to try a change.' };
  }
  if (note) {
    const line = text.trim().replace(/^(please\s+)?(add|note|write down|update this note|ergänze)\s*:?\s*(that\s+)?/i, '').replace(/\.$/, '');
    return { who: 'kontor', text: `Here is my change to “${noteById(note.id).title}”. Nothing is written until you apply it.`, card: { type: 'diff', note: note.id, add: [cap(line) + '.'] } };
  }
  if (/need|wait|warte/.test(t)) {
    const open = openNeeds();
    return open.length
      ? { who: 'kontor', text: `${open.length} ${open.length === 1 ? 'thing waits' : 'things wait'} on you. You can decide right here.`, card: { type: 'needs', ids: open.map(n => n.id) } }
      : { who: 'kontor', text: 'Nothing waits on you right now.' };
  }
  if (/stop|halt/.test(t)) {
    const p = mentioned(t);
    const ids = ag ? [ag.id] : agents().filter(a => statusOf(a) === 'working' && (!p || a.project === p)).map(a => a.id);
    if (!ids.length) return { who: 'kontor', text: `No agent is working${p ? ' on ' + p : ''}, so there is nothing to stop.` };
    return { who: 'kontor', text: `${ids.length} ${ids.length === 1 ? 'agent is' : 'agents are'} working${p ? ' on ' + p : ''}. Stop ${ids.length === 1 ? 'it' : 'them'}?`, card: { type: 'stop', ids } };
  }
  if (/start|spawn|fix|new agent/.test(t)) {
    const project = mentioned(t) || (ag && agents().find(a => a.id === ag.id).project) || 'kontor';
    const title = /test/.test(t) ? 'fix failing tests' : text.length > 34 ? text.slice(0, 33).trimEnd() + '…' : text;
    const a = { id: 'ks' + Date.now(), project, title, kind: 'mac', where: 'This Mac', st: 'working', doing: 'Reading the failing tests', cost: 0, model: 'Sonnet 5.5', age: 'just now' };
    state.started.unshift(a);
    return { who: 'kontor', text: `Started an agent on ${project}. It reads “Run go vet module-wide” from your know-how first.`, card: { type: 'start', id: a.id } };
  }
  if (/summar|today|heute/.test(t)) {
    const w = agents().filter(a => statusOf(a) === 'working').length;
    return { who: 'kontor', text: `Today: $2,108.20 across 37 sessions. ${w} agents are working and ${openNeeds().length} things wait on you. kontor cost the most ($970.31); acp-go-sdk fixed its flaky stream test and wrote that down as a lesson.` };
  }
  if (ag) {
    const a = agents().find(x => x.id === ag.id), ns = notesOf(a.id);
    return { who: 'kontor', text: `${a.project} · ${a.title} is ${STATUS_LABEL[statusOf(a)].toLowerCase()}: ${doingOf(a)}. ${ns.length ? 'It used ' + sentence(ns.map(n => '“' + n.title + '”')) + '.' : 'It has not used any know-how yet.'}` };
  }
  return { who: 'kontor', text: 'In the app, Claude answers this with everything Kontor sees. This click dummy understands: what needs me, stop or start agents, summarise today, and changes to a note you attach.' };
};
