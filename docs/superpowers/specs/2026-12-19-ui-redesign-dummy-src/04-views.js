/* ---------- Shell: sidebar, topbar, status bar ---------- */
const forcedRail = window.matchMedia ? window.matchMedia('(max-width: 800px)') : { matches: false };
const isRail = () => state.rail || forcedRail.matches;
const routeInfo = () => ROUTES[state.route] || { title: (state.pages.find(p => p.r === state.route) || { label: 'Page' }).label, primary: NEW_AGENT };

const NAV = [
  ['Monitor', [['zentrale', 'home', 'Zentrale'], ['fleet', 'fleet', 'Fleet', () => openNeeds().length, true], ['knowhow', 'book', 'Know-how'], ['github', 'pr', 'GitHub', () => ghFresh()]]],
  ['Build', [['pipeline', 'kanban', 'Pipeline', () => pipelineOpen()], ['schedules', 'clock', 'Schedules']]],
  ['Insights', [['insights', 'chart', 'Insights']]],
];
const navItem = ([r, icon, label, count, sig]) => {
  const c = count ? count() : 0;
  const cur = state.route === r;
  return `<a class="k-nav__item" href="#${r}" data-fk="nav-${r}" data-tip="${esc(label)}"${cur ? ' aria-current="page"' : ''}${isRail() ? ` aria-label="${esc(label)}${c ? ', ' + c : ''}"` : ''}>${ic(icon)}<span class="lbl">${esc(label)}</span>${c ? `<span class="k-count${sig ? ' k-count--signal' : ''}">${c}</span>` : ''}</a>`;
};

const renderSidebar = () => {
  const pages = [{ r: 'ops-board', label: 'Ops board' }, ...state.pages];
  $('#sidebar').innerHTML = `
    <div class="brand">
      <span class="logo logo--sm" role="img" aria-label="Kontor">${LOGO}</span>
      <span class="heading lbl">Kontor</span>
      <span class="live small lbl"><i class="k-dot k-dot--working" aria-hidden="true"></i>Live</span>
    </div>
    <nav class="k-nav side-nav" aria-label="Primary">
      ${NAV.map(([g, items]) => `<div class="k-nav__group">${g}</div>${items.map(navItem).join('')}`).join('')}
      <div class="k-nav__group">Pages</div>
      ${pages.map(p => navItem([p.r, 'layout', p.label])).join('')}
      <button class="k-nav__item k-nav__item--quiet" data-act="dlg" data-arg="new-page" data-tip="New page"${isRail() ? ' aria-label="New page"' : ''}>${ic('plus')}<span class="lbl">New page</span></button>
    </nav>
    <div class="k-nav side-foot">
      ${navItem(['history', 'history', 'History'])}
      <button class="k-nav__item" data-act="settings" data-tip="Settings"${isRail() ? ' aria-label="Settings"' : ''} data-fk="open-settings">${ic('gear')}<span class="lbl">Settings</span></button>
      <button class="k-nav__item k-nav__item--quiet nav-collapse" data-act="rail" data-tip="${state.rail ? 'Expand sidebar' : 'Collapse sidebar'}" aria-label="${state.rail ? 'Expand sidebar' : 'Collapse sidebar'}" aria-pressed="${state.rail}">${ic('panel')}<span class="lbl">Collapse sidebar</span></button>
    </div>`;
};

const renderTopbar = () => {
  const r = routeInfo();
  const p = r.primary;
  $('#topbar').innerHTML = `
    <h1 class="title trunc">${esc(r.title)}</h1>
    <span class="grow"></span>
    <button class="k-btn k-btn--ghost tb-btn" data-act="dlg" data-arg="palette" aria-label="Search" data-tip="Search">${ic('search')}<span class="tb-lbl">Search</span><kbd class="k-kbd tb-lbl">⌘K</kbd></button>
    <button class="k-btn k-btn--ghost tb-btn" data-act="ks-toggle" data-fk="ks-toggle" aria-pressed="${state.ks.open}" aria-label="Kontor session" data-tip="Kontor session (⌘J)">${ic('sparkle')}<span class="tb-lbl">Kontor session</span><kbd class="k-kbd tb-lbl">⌘J</kbd></button>
    <button class="k-btn k-btn--ghost tb-btn" data-act="notes" aria-pressed="${state.notes}" aria-label="Sparring notes" data-tip="Notes">${ic('message')}<span class="tb-lbl">Notes</span></button>
    ${p ? `<button class="k-btn k-btn--primary" data-act="${p.act}" data-arg="${p.arg}" data-note-target="primary">${ic(p.icon)}<span class="tb-prim">${esc(p.label)}</span></button>` : ''}`;
};

const meter = (pct, warn) => `<span class="k-meter${warn ? ' k-meter--warn' : ''}" aria-hidden="true"><i style="width:${pct}%"></i></span>`;
const renderStatus = () => {
  const g = (cls, key, body) => `<span class="sb-g ${cls}"><span class="k-statusbar__key">${key}</span>${body}</span>`;
  $('#status').innerHTML = [
    g('sb-usage', 'Usage', '5h 296.9M<span class="sb-7d"> · 7d 4,832.7M</span>'),
    '<i class="k-statusbar__sep sb-cpu" aria-hidden="true"></i>', g('sb-cpu', 'CPU', `${meter(36)} 36%`),
    '<i class="k-statusbar__sep sb-mem" aria-hidden="true"></i>', g('sb-mem k-statusbar__warn', 'MEM', `${meter(95, true)} 95%`),
    '<i class="k-statusbar__sep sb-disk" aria-hidden="true"></i>', g('sb-disk', 'Disk', '69%'),
    '<i class="k-statusbar__sep sb-today" aria-hidden="true"></i>', g('sb-today', 'Today', '$2,108.20'),
    '<span class="grow"></span><span class="sb-sample small">Sample data</span>',
  ].join('');
};

/* ---------- Shared bits ---------- */
const pill = st => `<span class="k-pill k-pill--${st}">${st === 'error' ? ic('alert') : ''}${STATUS_LABEL[st]}</span>`;
const dotCls = st => ({ working: ' k-dot--working', waiting: ' k-dot--waiting', error: ' k-dot--error' }[st] || '');
const where = a => `<span class="k-where">${ic(KIND[a.kind].icon)}${esc(a.where)}</span>`;
const btn = (label, act, arg, cls = 'k-btn--secondary', icon = '', extra = '') => `<button class="k-btn ${cls}" data-act="${act}"${arg !== undefined ? ` data-arg="${esc(arg)}"` : ''}${extra}>${icon ? ic(icon) : ''}${esc(label)}</button>`;
const chip = (act, arg, label, icon, count, pressed, sig) => `<button class="k-chip" data-act="${act}" data-arg="${arg}" aria-pressed="${pressed}">${ic(icon)}${esc(label)}<span class="k-count${sig && count ? ' k-count--signal' : ''}">${count}</span></button>`;

const agentRow = (a, sel = false, noteAttr = '') => {
  const st = statusOf(a), n = needOf(a);
  return `<li class="k-row"${sel ? ' aria-selected="true"' : ''}${noteAttr}>
    <span class="k-dot${dotCls(st)}" role="img" aria-label="${STATUS_LABEL[st]}"></span>
    <div class="min0">
      <div class="k-row__title"><button class="row-open" data-act="open-agent" data-arg="${a.id}"${sel ? ' aria-current="true"' : ''}>${esc(a.project)} · ${esc(a.title)}</button></div>
      <div class="k-row__meta">${where(a)}<span class="meta-doing">${esc(doingOf(a))}</span></div>
    </div>
    <div class="k-row__aside"><span class="k-mono small row-cost">${money(a.cost)}</span><span class="row-act">${n ? btn(n.rowAction, 'open-agent', a.id, 'k-btn--secondary k-btn--sm') : pill(st)}</span></div>
  </li>`;
};

/* ---------- Zentrale ---------- */
const answerForm = n => {
  const a = state.answer;
  if (a.for !== n.id) return '';
  return `<div class="answer" role="group" aria-label="Answer this question">
    <div class="answer__opts">${n.options.map(o => `<button class="k-chip" aria-pressed="${a.choice === o}" data-act="answer-pick" data-arg="${esc(o)}">${esc(o)}</button>`).join('')}</div>
    <div class="answer__row"><input class="k-input" id="answer-text" data-form="answer" placeholder="Or type an answer" aria-label="Type an answer" value="${esc(a.text)}" autocomplete="off"><button class="k-btn k-btn--secondary" id="answer-send" data-act="answer-send" data-arg="${n.id}"${a.choice || a.text.trim() ? '' : ' disabled'}>Send answer</button></div>
  </div>`;
};
const needActions = n => {
  if (n.type === 'perm') return btn('Deny', 'deny', n.id, 'k-btn--ghost k-btn--sm') + btn('Allow', 'allow', n.id, 'k-btn--secondary k-btn--sm');
  if (n.type === 'ask') return btn('Answer', 'answer-toggle', n.id, 'k-btn--secondary k-btn--sm', '', ` aria-expanded="${state.answer.for === n.id}"`);
  if (n.type === 'plan') return btn('Review plan', 'dlg', 'plan', 'k-btn--secondary k-btn--sm', 'eye');
  return btn('Review on GitHub', 'ext', 'github.com/lx-wnk/kontor/pull/591', 'k-btn--secondary k-btn--sm', 'ext');
};
const needItem = n => `<li class="need">
  <span class="need__icon">${ic(n.icon)}</span>
  <div class="min0">
    <div class="body-strong need__title">${esc(n.title)}${n.code ? ` <code class="mono-small need__code">${esc(n.code)}</code>` : ''}</div>
    <div class="k-row__meta"><span class="k-where">${ic(n.locIcon)}${esc(n.loc)}</span><span class="meta-doing">${esc(n.where)}</span><span>${esc(n.age)}</span></div>
  </div>
  <div class="need__act">${needActions(n)}</div>
  ${answerForm(n)}
</li>`;
const needsCard = open => `<section class="k-card k-card--signal" id="need-card" aria-labelledby="need-h">
  <div class="k-card__head"><h3 class="k-card__title" id="need-h">Needs you</h3>${open.length ? `<span class="k-count k-count--signal">${open.length}</span>` : ''}</div>
  ${open.length ? `<ul class="needs">${open.map(needItem).join('')}</ul>` : `<div class="k-card__body body soft">Nothing is waiting for you. Start an agent with New agent or in any terminal.</div>`}
</section>`;
const liveCard = () => `<section class="k-card" id="live-card" aria-labelledby="live-h">
  <div class="k-card__head"><h3 class="k-card__title" id="live-h">Live work</h3><a class="k-btn k-btn--ghost k-btn--sm" href="#fleet">All ${agents().length}${ic('chevron')}</a></div>
  <ul class="rows card-rows">${LIVE_IDS.map(id => agentRow(agents().find(a => a.id === id))).join('')}</ul>
</section>`;
const stat = (v, cap) => `<div><div class="title k-mono">${v}</div><div class="small muted">${cap}</div></div>`;
const todayCard = () => `<section class="k-card" aria-labelledby="today-h">
  <div class="k-card__head"><h3 class="k-card__title" id="today-h">Today</h3></div>
  <div class="k-card__body stats">${stat('$2,108.20', 'Cost')}${stat('612.4M', 'Tokens')}${stat('37', 'Sessions')}</div>
  <div class="k-card__foot small muted">$1,890.00 yesterday at this time</div>
</section>`;
const linkRow = (filter, icon, cls, text) => `<a class="link-row" href="#github" data-act="gh-filter" data-arg="${filter}"><span class="${cls}">${ic(icon)}</span><span class="grow">${text}</span>${ic('chevron')}</a>`;
const githubCard = () => {
  const f = ghFailing(), r = ghCount('review');
  return `<section class="k-card" aria-labelledby="gh-h">
    <div class="k-card__head"><h3 class="k-card__title" id="gh-h">GitHub</h3></div>
    <div class="k-card__body links">
      ${linkRow('mine', 'xCircle', 'tone-danger', `<span class="k-mono">${f}</span> failing ${f === 1 ? 'check' : 'checks'} on your pull requests`)}
      ${linkRow('review', 'hand', 'tone-signal', `<span class="k-mono">${r}</span> review ${r === 1 ? 'request' : 'requests'}`)}
    </div>
  </section>`;
};
const ksComposer = () => `<section class="k-card ks-compose" aria-labelledby="ksc-h" data-note="ks-composer">
  <div class="k-card__head"><h3 class="k-card__title row-flex" id="ksc-h">${ic('sparkle')}Kontor session</h3><span class="small muted trunc">Sees all ${agents().length} agents, the pipeline, GitHub and your vault</span></div>
  <div class="k-card__body stack-8">
    <div class="ks-z"><input class="k-input" id="ksz-input" data-form="ksz" placeholder="Ask anything, or tell your agents what to do" aria-label="Message to Kontor session" value="${esc(state.ks.zdraft || '')}" autocomplete="off">${btn('Send', 'ks-send-z', undefined, 'k-btn--secondary', 'send')}</div>
    <div class="chips">${KS_SUGGEST.map(t => `<button class="k-chip" data-act="ks-ask" data-arg="${esc(t)}">${esc(t)}</button>`).join('')}</div>
  </div>
</section>`;
const khCard = () => `<section class="k-card" aria-labelledby="kh-h">
  <div class="k-card__head"><h3 class="k-card__title" id="kh-h">Know-how</h3><a class="k-btn k-btn--ghost k-btn--sm" href="#knowhow">All ${KNOWHOW.length}${ic('chevron')}</a></div>
  <div class="k-card__body links">${KNOWHOW.filter(n => Object.values(n.refs).includes('wrote')).slice(0, 3).map(n => {
    const a = agents().find(x => x.id === Object.keys(n.refs).find(id => n.refs[id] === 'wrote'));
    return `<button class="link-row" data-act="open-note" data-arg="${n.id}"><span class="muted">${ic('file')}</span><span class="grow min0"><span class="body-strong trunc kh-line">${esc(n.title)}</span><span class="small muted trunc kh-line">Updated by ${esc(a.project)} · ${esc(a.title)} · ${esc(n.upd)}</span></span>${ic('chevron')}</button>`;
  }).join('')}</div>
</section>`;
const zentrale = () => {
  const open = openNeeds();
  const working = agents().filter(a => statusOf(a) === 'working').length;
  const head = open.length ? `${open.length} ${open.length === 1 ? 'needs' : 'need'} you` : 'Nothing needs you';
  const sum = (open.length ? cap(sentence(open.map(n => n.short))) + '. ' : 'Nothing is waiting. ') + `${working} agents are working.`;
  return `<div class="page">
    <div class="hero" data-note="hero"><h2 class="display">${head}</h2><p class="body soft">${esc(sum)}</p></div>
    ${ksComposer()}
    <div class="zgrid">
      <div class="zcol">${needsCard(open)}${liveCard()}</div>
      <div class="zcol">${todayCard()}${khCard()}${githubCard()}</div>
    </div>
  </div>`;
};
const opsBoard = () => `<div class="page"><div class="zgrid zgrid--even"><div class="zcol">${liveCard()}</div><div class="zcol">${todayCard()}${githubCard()}</div></div></div>`;
const userPage = () => `<div class="page"><div class="k-card empty"><p class="heading">This page is empty</p><p class="body soft">Add a widget to build your own view of the fleet. Widgets such as Live work, Today and GitHub come from Zentrale.</p>${btn('Add widget', 'stub', 'Widget picker is not part of this click dummy.', 'k-btn--secondary', 'plus')}</div></div>`;

/* ---------- Fleet ---------- */
const transcript = a => {
  const st = statusOf(a);
  const lines = [...(TX[a.project] || TX.kontor), [TX_LAST[st], doingOf(a)]];
  return lines.map(([k, v]) => `<div class="tx__line"><span class="tx__k">${esc(k)}</span><span class="tx__v">${esc(v)}</span></div>`).join('');
};
const facts = a => [
  ['Project', projectPath(a.project)], ['Branch', a.title.includes('/') ? a.title : 'main'],
  ['Model', a.model], ['Cost', money(a.cost)], ['Running for', a.age], ['Where', a.where],
].map(([k, v]) => `<div><dt class="small muted">${k}</dt><dd class="mono-small">${esc(v)}</dd></div>`).join('');
const detailActions = a => {
  const st = statusOf(a), n = needOf(a);
  const tx = btn('Open transcript', 'stub', 'The full transcript opens in a tab.', 'k-btn--ghost', 'terminal');
  let main = '';
  if (n && n.type === 'perm') main = btn('Deny', 'deny', n.id, 'k-btn--ghost') + btn('Allow', 'allow', n.id, 'k-btn--secondary');
  else if (n && n.type === 'ask') main = btn('Answer', 'answer-toggle', n.id, 'k-btn--secondary', '', ` aria-expanded="${state.answer.for === n.id}"`);
  else if (n && n.type === 'plan') main = btn('Review plan', 'dlg', 'plan', 'k-btn--secondary', 'eye');
  else if (n) main = btn('Review on GitHub', 'ext', 'github.com/lx-wnk/kontor/pull/591', 'k-btn--secondary', 'ext');
  else if (a.kind === 'cloud') main = btn('Open in claude.ai', 'ext', 'claude.ai/code/session_01Hk4mQ', 'k-btn--secondary', 'ext');
  else if (st === 'working') main = btn('Stop agent', 'stop', a.id, 'k-btn--danger', 'stop');
  else if (st === 'idle') main = btn('Resume', 'resume', a.id, 'k-btn--secondary', 'play');
  return main + btn('Ask Kontor session', 'ks-agent', a.id, 'k-btn--ghost', 'sparkle') + tx;
};
const agentKnowhow = a => {
  const ns = notesOf(a.id);
  return `<div class="stack-8" data-note="agent-kh"><h3 class="label muted">Know-how</h3>${ns.length ? `<div class="links links--flush">${ns.map(n => `<button class="link-row" data-act="open-note" data-arg="${n.id}"><span class="muted">${ic('file')}</span><span class="grow trunc">${esc(n.title)}</span><span class="small muted">${n.refs[a.id] === 'wrote' ? 'Wrote' : 'Read'}</span>${ic('chevron')}</button>`).join('')}</div>` : '<p class="small muted">This agent has not used a note yet.</p>'}</div>`;
};
const detail = a => {
  const st = statusOf(a), n = needOf(a);
  return `<aside class="detail" aria-label="Session details" data-note="detail" data-sk="detail">
    <div class="detail__head">${pill(st)}<span class="grow"></span><button class="k-btn k-btn--ghost k-btn--icon" data-act="close-agent" aria-label="Close details">${ic('x')}</button></div>
    <h2 class="title">${esc(a.project)} · ${esc(a.title)}</h2>
    <div class="small">${where(a)}</div>
    <dl class="facts">${facts(a)}</dl>
    ${agentKnowhow(a)}
    <div class="stack-8"><h3 class="label muted">Last lines</h3><div class="tx mono-small">${transcript(a)}</div></div>
    ${n && n.type === 'ask' ? answerForm(n) : ''}
    <div class="detail__actions">${detailActions(a)}</div>
  </aside>`;
};
const fleet = () => {
  const f = state.fleet.filter;
  const list = fleetSorted(agents().filter(FLEET_FILTERS.find(x => x.id === f).test));
  const sel = state.fleet.sel && agents().find(a => a.id === state.fleet.sel);
  const firstRemote = (list.find(a => a.kind === 'remote') || {}).id;
  const rows = list.map(a => agentRow(a, sel && sel.id === a.id, a.id === firstRemote ? ' data-note="row-remote"' : '')).join('');
  return `<div class="fleet${sel ? ' has-detail' : ''}">
    <div class="fleet__main">
      <div class="chips" role="group" aria-label="Filter sessions" data-note="chips">${FLEET_FILTERS.map(c => chip('fleet-filter', c.id, c.label, c.icon, fleetCount(c.id), f === c.id, c.id === 'needs')).join('')}</div>
      ${f === 'cloud' ? `<div class="k-notice k-notice--info" data-note="cloud-notice">${ic('info')}<span class="grow">Kontor lists cloud sessions it started or imported. Sessions started on claude.ai appear after you import their link.</span>${btn('Import session', 'dlg', 'import', 'k-btn--secondary k-btn--sm')}</div>` : ''}
      <div class="fleet__scroll" data-sk="fleet-list">${list.length ? `<div class="k-card card-pad"><ul class="rows">${rows}</ul></div>` : `<div class="k-card empty"><p class="heading">No agents here</p><p class="body soft">Nothing matches this filter. Start one with New agent or in any terminal.</p></div>`}</div>
    </div>
    ${sel ? detail(sel) : ''}
  </div>`;
};

/* ---------- Know-how ---------- */
const mdBody = lines => {
  let out = '', ul = false;
  for (const l of lines) {
    const li = l.startsWith('- ');
    if (ul && !li) { out += '</ul>'; ul = false; }
    if (li) { if (!ul) { out += '<ul class="kh-ul">'; ul = true; } out += `<li>${esc(l.slice(2))}</li>`; }
    else if (l.startsWith('## ')) out += `<h3 class="heading">${esc(l.slice(3))}</h3>`;
    else out += `<p class="body">${esc(l)}</p>`;
  }
  return out + (ul ? '</ul>' : '');
};
const khRows = list => list.length ? list.map(n => {
  const used = Object.keys(n.refs).length, cur = state.kh.sel === n.id;
  return `<li class="k-row"${cur ? ' aria-selected="true"' : ''}><span class="muted kh-ic">${ic('file')}</span><div class="min0"><div class="k-row__title"><button class="row-open" data-act="open-note" data-arg="${n.id}"${cur ? ' aria-current="true"' : ''}>${esc(n.title)}</button></div><div class="k-row__meta"><span class="mono-small trunc">${esc(n.path)}</span></div></div><div class="k-row__aside"><span class="small muted">${used} ${used === 1 ? 'agent' : 'agents'}</span></div></li>`;
}).join('') : '<li class="body soft kh-empty">No note matches. Ask the Kontor session to write one.</li>';
const usedRow = (id, role) => {
  const a = agents().find(x => x.id === id), st = statusOf(a);
  return `<li class="k-row"><span class="k-dot${dotCls(st)}" role="img" aria-label="${STATUS_LABEL[st]}"></span><div class="min0"><div class="k-row__title"><button class="row-open" data-act="open-agent" data-arg="${a.id}">${esc(a.project)} · ${esc(a.title)}</button></div><div class="k-row__meta">${where(a)}</div></div><div class="k-row__aside"><span class="k-pill k-pill--${role === 'wrote' ? 'info' : 'idle'}">${role === 'wrote' ? 'Wrote' : 'Read'}</span></div></li>`;
};
const noteView = n => {
  const added = state.khEdits[n.id] || [], refs = Object.entries(n.refs).sort((x, y) => (x[1] === 'wrote' ? 0 : 1) - (y[1] === 'wrote' ? 0 : 1));
  return `<article class="kh-note" aria-labelledby="kh-title" data-sk="kh-note">
    <div class="row-flex small muted"><span class="mono-small trunc grow">${esc(n.path)}</span><span>Updated ${added.length ? 'just now by Kontor session' : esc(n.upd)}</span></div>
    <h2 class="title" id="kh-title">${esc(n.title)}</h2>
    <div class="detail__actions">${btn('Edit with Kontor session', 'ks-note', n.id, 'k-btn--secondary', 'sparkle', ' data-note="kh-edit"')}${btn('Open in Obsidian', 'ext', 'obsidian://open?vault=Kontor&file=' + n.path, 'k-btn--ghost', 'ext')}</div>
    <div class="kh-body">${mdBody(n.body)}${added.length ? `<div class="kh-added"><span class="label muted">Added by Kontor session</span>${mdBody(added)}</div>` : ''}</div>
    ${n.links.length ? `<div class="stack-8"><h3 class="label muted">Linked notes</h3><div class="chips">${n.links.map(id => `<button class="k-chip" data-act="open-note" data-arg="${id}">${ic('file')}${esc(noteById(id).title)}</button>`).join('')}</div></div>` : ''}
    <section class="stack-8" data-note="kh-used" aria-labelledby="kh-used-h"><h3 class="label muted" id="kh-used-h">Used by agents · ${refs.length}</h3><div class="k-card card-pad"><ul class="rows">${refs.map(([id, role]) => usedRow(id, role)).join('')}</ul></div></section>
  </article>`;
};
const knowhow = () => {
  const sel = noteById(state.kh.sel);
  return `<div class="kh">
    <div class="kh__side">
      <div class="chips" role="group" aria-label="Filter notes">${KH_FOLDERS.map(([id, label, icon]) => chip('kh-folder', id, label, icon, KNOWHOW.filter(n => id === 'all' || n.folder === id).length, state.kh.folder === id)).join('')}</div>
      <input class="k-input" id="kh-search" data-form="kh" type="search" placeholder="Search notes" aria-label="Search notes" value="${esc(state.kh.q)}" autocomplete="off">
      <div class="kh__scroll" data-sk="kh-list" data-note="kh-list"><div class="k-card card-pad"><ul class="rows" id="kh-rows">${khRows(khList())}</ul></div></div>
    </div>
    ${sel ? noteView(sel) : ''}
  </div>`;
};

/* ---------- GitHub ---------- */
const ghRow = (i, first) => {
  const ciP = i.ci ? `<span class="k-pill k-pill--${CI[i.ci][0]}"${first ? ' data-note="gh-ci"' : ''}>${ic(CI[i.ci][2])}${CI[i.ci][1]}</span>` : '';
  const rvP = i.rv ? `<span class="k-pill k-pill--${RV[i.rv][0]}">${RV[i.rv][1]}</span>` : (i.label ? `<span class="k-pill k-pill--idle">${esc(i.label)}</span>` : '');
  return `<li class="k-row k-row--gh${i.fresh ? ' is-fresh' : ''}">
    <span class="gh-ic">${ic(i.type)}</span>
    <div class="min0">
      <div class="k-row__title"><button class="row-open" data-act="ext" data-arg="github.com/${esc(i.repo)}/${i.type === 'pr' ? 'pull' : 'issues'}/${i.n}">${esc(i.title)}</button></div>
      <div class="k-row__meta"><span class="mono-small">${esc(i.repo)}#${i.n}</span><span>@${esc(i.author)}</span><span>${esc(i.upd)}</span></div>
    </div>
    <div class="k-row__aside">${ciP}${rvP}<button class="k-btn k-btn--ghost k-btn--icon k-btn--sm" data-act="gh-menu" data-arg="${i.id}" aria-haspopup="menu" aria-expanded="${state.menu === i.id}" aria-label="More actions for ${esc(i.repo)}#${i.n}"${first ? ' data-note-target="gh-menu"' : ''}>${ic('ellipsis')}</button></div>
  </li>`;
};
const github = () => {
  const f = state.gh.filter;
  const items = ghItems().filter(i => f === 'all' || i.cat === f);
  return `<div class="page">
    <div class="gh-head" data-note="gh-head">
      <p class="body soft grow">Tracking every repository you are involved in · <span class="mono">${ghTracked()}</span> repositories · <span class="mono">${excludes().length}</span> excluded</p>
      <button class="k-btn k-btn--ghost k-btn--sm" data-act="settings" data-arg="integrations">Manage${ic('chevron')}</button>
      <button class="k-btn k-btn--secondary" data-act="refresh"${state.gh.busy ? ' disabled' : ''}>${ic('refresh')}${state.gh.busy ? 'Refreshing…' : 'Refresh'}</button>
    </div>
    <div class="chips" role="group" aria-label="Filter GitHub items" data-note="chips">${GH_FILTERS.map(c => chip('gh-filter', c.id, c.label, c.icon, ghCount(c.id), f === c.id, c.id === 'review')).join('')}</div>
    ${items.length ? `<div class="k-card card-pad"><ul class="rows">${items.map((i, ix) => ghRow(i, ix === 0)).join('')}</ul></div>` : `<div class="k-card empty"><p class="heading">Nothing here</p><p class="body soft">No items match this filter. Kontor checks every tracked repository again on Refresh.</p></div>`}
  </div>`;
};

/* ---------- Pipeline ---------- */
const taskCard = t => {
  const need = t.need && !state.resolved[t.need];
  const st = need ? 'waiting' : t.st;
  return `<li class="k-card task"${need ? ' data-note="plan-card"' : ''}>
    <div class="task__head"><div class="body-strong">${esc(t.title)}</div>${need ? '<span class="k-pill k-pill--waiting">Plan ready</span>' : ''}</div>
    <div class="k-row__meta"><span class="k-where">${ic('folder')}${esc(t.project)}</span><span class="k-pill k-pill--idle">${esc(t.prio)}</span></div>
    <div class="task__foot"><span class="k-where"><i class="k-dot${dotCls(st)}" aria-hidden="true"></i>${esc(t.agent)}</span></div>
  </li>`;
};
const pipeline = () => `<div class="page page--flush"><div class="board" data-note="board" data-sk="board">${COLS.map(([id, label]) => {
  const ts = tasks().filter(t => colOf(t) === id);
  return `<section class="col" aria-label="${label}"><div class="col__head"><h3 class="label muted">${label}</h3><span class="k-count">${ts.length}</span></div><ul class="col__list">${ts.map(taskCard).join('')}</ul></section>`;
}).join('')}</div></div>`;

/* ---------- Schedules ---------- */
const schedRow = (s, first) => {
  const run = state.running[s.id];
  const last = state.ran[s.id] ? ['ok', 'Just now'] : [s.last, s.lastAt];
  const lp = run ? '<span class="k-pill k-pill--working">Running</span>' : last[0] === 'ok' ? `<span class="k-pill k-pill--working">${ic('check')}Succeeded</span>` : `<span class="k-pill k-pill--error">${ic('alert')}Failed</span>`;
  return `<li class="k-row sched">
    <span class="gh-ic">${ic('clock')}</span>
    <div class="min0"><div class="k-row__title">${esc(s.name)}</div><div class="k-row__meta"><span class="k-where">${ic('folder')}${esc(s.project)}</span><span>${esc(s.when)}</span></div></div>
    <div class="k-row__aside sched__aside"><span class="sched__last">${lp}<span class="small muted">${run ? 'Started just now' : esc(last[1])}</span></span><span class="small muted sched__next">Next: ${esc(s.next)}</span>
    <button class="k-btn k-btn--secondary k-btn--sm" data-act="run-now" data-arg="${s.id}"${run ? ' disabled' : ''}${first ? ' data-note-target="run-now"' : ''}>${ic('play')}${run ? 'Running…' : 'Run now'}</button></div>
  </li>`;
};
const schedules = () => `<div class="page"><div class="k-card card-pad" data-note="sched-list"><ul class="rows">${[...state.scheds, ...SCHEDULES].map((s, i) => schedRow(s, i === 0)).join('')}</ul></div></div>`;

/* ---------- Insights ---------- */
const niceStep = max => [10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000].find(s => s * 5 >= max);
const insights = () => {
  const k = state.ins.project, sc = INSIGHT_SCALE[k];
  const vals = DAILY.map(v => v * sc);
  const sum7 = vals.slice(-7).reduce((a, b) => a + b, 0);
  const step = niceStep(Math.max(...vals)), top = step * 5;
  const kpi = (v, cap, sub) => `<div class="k-card kpi"><div class="display k-mono">${v}</div><div class="small soft">${cap}</div><div class="small muted">${sub}</div></div>`;
  const maxSeq = TOOL_SEQS[0][1];
  return `<div class="page">
    <div class="row-flex ins-head">
      <label class="k-field ins-select"><span class="k-field__label">Project</span><select class="k-select" id="ins-project" data-form="ins-project">${['all', ...PROJECT_IDS].map(p => `<option value="${p}"${k === p ? ' selected' : ''}>${p === 'all' ? 'All projects' : p}</option>`).join('')}</select></label>
      <span class="small muted grow ins-range">Last 14 days, to Dec 18</span>
    </div>
    <div class="kpis" data-note="kpis">${kpi(money(sum7), 'Cost, 7 days', '+18% on the 7 days before')}${kpi(num(Math.round(4832.7 * sc * 10) / 10) + 'M', 'Tokens, 7 days', 'Input, output and cache')}${kpi(num(Math.round(212 * sc)), 'Sessions, 7 days', 'Local, remote control and cloud')}${kpi({ all: 94, kontor: 92, 'acp-go-sdk': 95, homepage: 97, 'ops-scripts': 91 }[k] + '%', 'Success rate', 'Sessions that ended without error')}</div>
    <section class="k-card chart-card" aria-labelledby="chart-h" data-note="chart">
      <div class="k-card__head"><h3 class="k-card__title" id="chart-h">Cost per day</h3><span class="small muted">December 2026</span></div>
      <div class="chart" role="group" aria-label="Cost per day, December 5 to 18">
        <div class="chart__y mono-small" aria-hidden="true">${[5, 4, 3, 2, 1, 0].map((v, i) => `<span style="top:${i * 20}%">$${num(v * step)}</span>`).join('')}</div>
        <div class="chart__plot">${vals.map((v, i) => { const d = DAILY_FIRST_DAY + i, today = i === vals.length - 1; return `<div class="bar-col"><div class="bar${today ? ' bar--today' : ''}" tabindex="0" style="height:${(v / top * 100).toFixed(1)}%" data-v="Dec ${d}: ${money(v)}" aria-label="Dec ${d}: ${money(v)}"></div></div>`; }).join('')}</div>
        <div></div>
        <div class="chart__x mono-small" aria-hidden="true">${vals.map((v, i) => `<span${i === vals.length - 1 ? ' class="is-today"' : ''}>${DAILY_FIRST_DAY + i}</span>`).join('')}</div>
      </div>
    </section>
    <section class="k-card" aria-labelledby="tools-h" data-note="tools">
      <div class="k-card__head"><h3 class="k-card__title" id="tools-h">Top tool sequences</h3><span class="small muted">Last 7 days</span></div>
      <ul class="rows card-rows">${TOOL_SEQS.map(([seq, n, avg]) => `<li class="k-row seq"><div class="seq__tools">${seq.map(t => `<code class="tool mono-small">${t}</code>`).join(ic('chevron'))}</div><div class="seq__bar" aria-hidden="true"><i style="width:${(n / maxSeq * 100).toFixed(0)}%"></i></div><span class="k-mono small seq__n">${num(Math.round(n * sc))}</span><span class="k-mono small muted seq__avg">${avg} avg</span></li>`).join('')}</ul>
    </section>
  </div>`;
};

/* ---------- History ---------- */
const OUTCOME = { Finished: ['working', 'check'], Failed: ['error', 'alert'], Stopped: ['idle', 'stop'] };
const histRows = () => {
  const q = state.hist.q.trim().toLowerCase();
  const rows = HISTORY.filter(h => !q || [h.title, h.project, h.where, h.outcome].join(' ').toLowerCase().includes(q));
  if (!rows.length) return `<tr><td colspan="6" class="tbl__empty">No past sessions match “${esc(state.hist.q)}”. Clear the search to see all ${HISTORY.length}.</td></tr>`;
  return rows.map(h => `<tr>
    <td class="tbl__title">${esc(h.title)}</td><td class="col-project">${esc(h.project)}</td>
    <td class="col-where"><span class="k-where">${ic(KIND[h.kind].icon)}${esc(h.where)}</span></td>
    <td class="small muted col-ended">${esc(h.ended)}</td><td class="k-mono small tbl__num">${money(h.cost)}</td>
    <td><span class="k-pill k-pill--${OUTCOME[h.outcome][0]}">${ic(OUTCOME[h.outcome][1])}${h.outcome}</span></td></tr>`).join('');
};
const historyPage = () => `<div class="page">
  <div class="row-flex"><label class="k-field hist-search" data-note="hist-search"><span class="k-field__label">Search sessions</span><input class="k-input" id="hist-q" type="search" data-form="hist" placeholder="Title, project, where or outcome" value="${esc(state.hist.q)}" autocomplete="off"></label></div>
  <div class="k-card card-pad" data-note="hist-table"><table class="tbl"><thead><tr><th scope="col">Session</th><th scope="col" class="col-project">Project</th><th scope="col" class="col-where">Where</th><th scope="col" class="col-ended">Ended</th><th scope="col" class="tbl__num">Cost</th><th scope="col">Outcome</th></tr></thead><tbody id="hist-body">${histRows()}</tbody></table></div>
</div>`;

/* ---------- Setup wizard ---------- */
const CMD = 'claude mcp add kontor --transport http http://127.0.0.1:13120/mcp';
const WIZ = [
  [1, 'Claude Code'],
  [2, 'Connect Kontor to Claude Code'],
  [3, 'See sessions you start in a terminal'],
  [4, 'GitHub'],
  [5, 'Done'],
];
const wizBody = n => {
  const w = state.wiz;
  const back = n > 2 ? btn('Back', 'wiz-back', '', 'k-btn--ghost', 'arrowLeft') : '';
  if (n === 2) return `<p>Claude Code needs to know Kontor exists. Connecting adds Kontor as an MCP server, so agents can report back and you can steer them from here.</p>
    <div class="k-code"><span class="mono">${esc(CMD)}</span><button class="k-btn k-btn--ghost k-btn--sm" data-act="wiz-copy">${ic(w.copied ? 'check' : 'copy')}${w.copied ? 'Copied' : 'Copy'}</button></div>
    <div class="wiz__actions"><button class="k-btn k-btn--primary" data-act="wiz-connect"${w.checking ? ' disabled' : ''}>${w.checking ? 'Checking…' : 'Connect automatically'}</button></div>`;
  if (n === 3) return `<p>Kontor can also see sessions you start in any terminal. It installs two small hooks in your Claude Code settings: one for permission requests and one for session end.</p>
    <div class="wiz__actions"><button class="k-btn k-btn--primary" data-act="wiz-next" data-arg="Installed 2 hooks in ~/.claude/settings.json">Install hooks</button><button class="k-btn k-btn--ghost" data-act="wiz-next" data-arg="Skipped. Terminal sessions will not appear.">Skip</button>${back}</div>`;
  if (n === 4) return `<p>Optional. Kontor found the GitHub CLI and can use it to track your pull requests, reviews and issues. Your token stays in <code class="mono-small">gh</code>.</p>
    <div class="wiz__actions"><button class="k-btn k-btn--primary" data-act="wiz-next" data-arg="Signed in as @you via gh · 37 repositories">Use GitHub CLI</button><button class="k-btn k-btn--ghost" data-act="wiz-next" data-arg="Skipped. Add GitHub later in Settings.">Skip</button>${back}</div>`;
  const rows = [1, 2, 3, 4].map(i => `<li>${ic(String(w.results[i] || '').startsWith('Skipped') || !w.results[i] ? 'info' : 'checkCircle', String(w.results[i] || '').startsWith('Skipped') ? '' : 'tone-patina')}<span>${esc(w.results[i] || 'Not set up')}</span></li>`).join('');
  return `<ul class="summary">${rows}</ul><div class="wiz__actions"><a class="k-btn k-btn--primary" href="#zentrale" data-act="wiz-done">Open Kontor</a>${back}</div>`;
};
const setup = () => {
  const w = state.wiz;
  return `<div class="page wiz">
    <header class="wiz__head"><span class="logo logo--lg" role="img" aria-label="Kontor" data-note="wiz-logo">${LOGO}</span><div><h2 class="title">Set up Kontor</h2><p class="body soft">Four quick checks. Kontor tests each one and moves on by itself.</p></div></header>
    <ol class="k-steps" data-note="wiz-steps">${WIZ.map(([n, title]) => {
      const cls = n < w.step ? 'done' : n === w.step ? 'current' : 'todo';
      const opt = n === 4 && cls === 'todo' ? ' <span class="small muted">optional</span>' : '';
      const body = cls === 'done' ? `<span class="small">${esc(w.results[n] || '')}</span>` : cls === 'current' ? wizBody(n) : '';
      return `<li class="k-step k-step--${cls}"${cls === 'current' ? ' aria-current="step"' : ''}><span class="k-step__mark">${cls === 'done' ? ic('check') : n}</span><div class="k-step__title">${esc(title)}${opt}</div>${body ? `<div class="k-step__body">${body}</div>` : ''}</li>`;
    }).join('')}</ol>
  </div>`;
};

const PAGES = { zentrale, fleet, knowhow, github, pipeline, schedules, insights, history: historyPage, setup, 'ops-board': opsBoard };
const renderPane = () => { $('#pane').classList.toggle('pane--flush', state.route === 'fleet' || state.route === 'knowhow'); $('#pane').innerHTML = (PAGES[state.route] || userPage)(); };
