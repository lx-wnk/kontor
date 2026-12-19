/* ---------- Dialog frames ---------- */
const dlgHead = (title, id = 'dlg-title') => `<div class="k-dialog__head"><h2 class="k-dialog__title" id="${id}">${esc(title)}</h2><button class="k-btn k-btn--ghost k-btn--icon" data-act="close" aria-label="Close">${ic('x')}</button></div>`;
const dlg = (inner, cls = '') => `<div class="scrim" data-scrim><div class="k-dialog dlg ${cls}" role="dialog" aria-modal="true" aria-labelledby="dlg-title" tabindex="-1">${inner}</div></div>`;
const foot = (...btns) => `<div class="k-dialog__foot">${btns.join('')}</div>`;

/* Small single-purpose forms share one renderer. */
const slugify = s => s.toLowerCase().trim().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'page';
const FORMS = {
  'new-task': {
    title: 'New task', submit: 'Create task', first: 'title',
    fields: [{ k: 'title', label: 'Title', ph: 'Wizard re-check on focus' }, { k: 'project', label: 'Project', opts: PROJECT_IDS }, { k: 'prio', label: 'Priority', opts: ['High', 'Medium', 'Low'] }],
    init: () => ({ title: '', project: 'kontor', prio: 'Medium' }),
    ok: f => { state.tasks.unshift({ id: 'tn' + Date.now(), col: 'backlog', title: f.title.trim(), project: f.project, prio: f.prio, agent: 'Not assigned', st: 'idle' }); toast(`Added “${f.title.trim()}” to Backlog.`); },
  },
  'new-schedule': {
    title: 'New schedule', submit: 'Create schedule', first: 'name',
    fields: [{ k: 'name', label: 'Name', ph: 'Nightly lint sweep' }, { k: 'when', label: 'When', opts: ['Weekdays 08:47', 'Every 4 hours', 'Mondays 06:00', 'Every night, 02:00'] }, { k: 'project', label: 'Project', opts: PROJECT_IDS }],
    init: () => ({ name: '', when: 'Weekdays 08:47', project: 'kontor' }),
    ok: f => { state.scheds.unshift({ id: 'sn' + Date.now(), name: f.name.trim(), project: f.project, when: f.when, last: 'ok', lastAt: 'Not run yet', next: 'Soon' }); toast(`Created schedule “${f.name.trim()}”.`); },
  },
  'new-page': {
    title: 'New page', submit: 'Create page', first: 'name',
    fields: [{ k: 'name', label: 'Page name', ph: 'Release watch', hint: 'Pages are your own views of the fleet. They appear in the sidebar.' }],
    init: () => ({ name: '' }),
    ok: f => { const r = 'page-' + slugify(f.name); state.pages.push({ r, label: f.name.trim() }); state.dialog = null; location.hash = r; },
  },
  import: {
    title: 'Import a cloud session', submit: 'Import', first: 'link',
    fields: [{ k: 'link', label: 'Session link', ph: 'https://claude.ai/code/session_…', mono: true, hint: 'Paste the link from claude.ai or the Claude app.' }],
    init: () => ({ link: '' }),
    check: f => /^https:\/\/claude\.ai\/code\/session_[A-Za-z0-9]+/.test(f.link.trim()) ? '' : 'Start with https://claude.ai/code/session_ and paste the full link.',
    ok: f => {
      const id = f.link.trim().split('session_')[1].slice(0, 6);
      state.started.unshift({ id: 'imp' + Date.now(), project: 'kontor', title: 'session_' + id, kind: 'cloud', where: 'Cloud · work account', st: 'idle', doing: 'Imported just now', cost: 0, model: 'Sonnet 5.5', age: 'unknown' });
      state.fleet.filter = 'cloud'; state.dialog = null; toast('Imported the cloud session. It now appears in Fleet.'); location.hash = 'fleet';
    },
  },
};
const formField = (F, f, d, x) => {
  const id = 'f-' + x.k;
  const err = d.error && x.k === F.first ? d.error : '';
  const ctl = x.opts
    ? `<select class="k-select" id="${id}" data-form="dlgf" data-k="${x.k}">${x.opts.map(o => `<option${f[x.k] === o ? ' selected' : ''}>${esc(o)}</option>`).join('')}</select>`
    : `<input class="k-input${x.mono ? ' k-input--mono' : ''}" id="${id}" data-form="dlgf" data-k="${x.k}" placeholder="${esc(x.ph || '')}" value="${esc(f[x.k])}" autocomplete="off"${err ? ' aria-invalid="true"' : ''} data-autofocus${x.hint ? ` aria-describedby="${id}-h"` : ''}>`;
  return `<div class="k-field"><label class="k-field__label" for="${id}">${x.label}</label>${ctl}${err ? `<span class="k-field__error" id="${id}-h">${ic('alert')}${esc(err)}</span>` : x.hint ? `<span class="k-field__hint" id="${id}-h">${x.hint}</span>` : ''}</div>`;
};
const formDialog = d => {
  const F = FORMS[d.type];
  return dlg(`${dlgHead(F.title)}<div class="k-dialog__body">${F.fields.map(x => formField(F, d.f, d, x)).join('')}</div>${foot(btn('Cancel', 'close', undefined, 'k-btn--ghost'), `<button class="k-btn k-btn--primary" id="form-submit" data-act="form-submit"${d.f[F.first].trim() ? '' : ' disabled'}>${F.submit}</button>`)}`);
};

/* New agent: project, spawner, where, prompt. */
const newAgentDialog = d => {
  const f = d.f, ollama = f.spawner.startsWith('Ollama');
  const sel = (k, opts, label) => `<label class="k-field"><span class="k-field__label">${label}</span><select class="k-select" data-form="na" data-k="${k}">${opts.map(o => `<option${f[k] === o ? ' selected' : ''}>${esc(o)}</option>`).join('')}</select></label>`;
  return dlg(`${dlgHead('New agent')}<div class="k-dialog__body">
    ${sel('project', PROJECT_IDS, 'Project')}
    ${sel('spawner', SPAWNERS, 'Spawner')}
    <div class="k-field"><span class="k-field__label" id="na-where">Where</span>
      <div class="k-seg" role="radiogroup" aria-labelledby="na-where">
        <button class="k-seg__btn" role="radio" aria-checked="${f.where === 'mac'}" data-act="na-where" data-arg="mac">${ic('laptop')}This Mac</button>
        <button class="k-seg__btn" role="radio" aria-checked="${f.where === 'cloud'}" data-act="na-where" data-arg="cloud"${ollama ? ' disabled' : ''}>${ic('cloud')}Cloud</button>
      </div>
      <span class="k-field__hint">${ollama ? 'Ollama runs on this Mac only.' : f.where === 'cloud' ? 'Runs on claude.ai. You can watch it in Fleet and open it there.' : 'Runs in a terminal session on this Mac.'}</span>
    </div>
    <label class="k-field"><span class="k-field__label">Prompt</span><textarea class="k-input k-textarea" id="na-prompt" data-form="na" data-k="prompt" placeholder="Fix the flaky stream test and open a pull request." rows="4" data-autofocus>${esc(f.prompt)}</textarea></label>
  </div>${foot(btn('Cancel', 'close', undefined, 'k-btn--ghost'), `<button class="k-btn k-btn--primary" id="form-submit" data-act="na-start"${f.prompt.trim() ? '' : ' disabled'}>Start</button>`)}`);
};

const planDialog = () => {
  const done = state.resolved['n-plan'];
  return dlg(`${dlgHead('Plan: Settings IA')}<div class="k-dialog__body">
    <div class="k-row__meta"><span class="k-where">${ic('folder')}kontor</span><span>Opus 4.7</span><span>Ready 8 min ago</span></div>
    <ol class="plan">${PLAN_STEPS.map(s => `<li>${esc(s)}</li>`).join('')}</ol>
    <div class="k-notice k-notice--info">${ic('info')}<span>Approving moves the task to In progress and lets the agent start. You can stop it any time from Fleet.</span></div>
  </div>${foot(btn('Request changes', 'plan-changes', undefined, 'k-btn--ghost'), `<button class="k-btn k-btn--primary" data-act="plan-approve" data-autofocus${done ? ' disabled' : ''}>Approve plan</button>`)}`);
};

const paletteItems = () => { const q = (state.dialog.q || '').trim().toLowerCase(); return PALETTE.filter(p => !q || p.label.toLowerCase().includes(q)); };
const paletteList = () => { const items = paletteItems(); return items.length ? items.map(p => `<button class="pal__item" role="option" data-act="pal" data-arg="${p.id}">${ic(p.icon)}<span class="grow">${esc(p.label)}</span>${p.go ? `<span class="small muted">Page</span>` : ''}</button>`).join('') : '<p class="pal__empty body soft">Nothing matches. Try a page name or New agent.</p>'; };
const paletteDialog = () => `<div class="scrim scrim--top" data-scrim><div class="k-dialog dlg dlg--pal" role="dialog" aria-modal="true" aria-label="Search" tabindex="-1">
  <div class="pal__head">${ic('search')}<input class="pal__input" id="pal-q" data-form="pal" placeholder="Search pages and actions" aria-label="Search pages and actions" value="${esc(state.dialog.q || '')}" autocomplete="off" data-autofocus><kbd class="k-kbd">Esc</kbd></div>
  <div class="pal__list" id="pal-list" role="listbox" aria-label="Results">${paletteList()}</div></div></div>`;

/* ---------- Settings ---------- */
const P = k => state.prefs[k];
const grp = (title, body, attrs = '') => `<section class="grp" id="s-${slugify(title)}"${attrs}><h3 class="heading">${title}</h3>${body}</section>`;
const fld = (id, label, control, hint) => `<div class="k-field"><label class="k-field__label" for="${id}">${label}</label>${control}${hint ? `<span class="k-field__hint" id="${id}-h">${hint}</span>` : ''}</div>`;
const inp = (k, o = {}) => `<input class="k-input${o.mono ? ' k-input--mono' : ''}" id="p-${k}" data-pref="${k}" type="${o.type || 'text'}" value="${esc(P(k))}" placeholder="${esc(o.ph || '')}" autocomplete="off" spellcheck="false">`;
const selp = (k, opts) => `<select class="k-select" id="p-${k}" data-pref="${k}">${opts.map(o => `<option${P(k) === o ? ' selected' : ''}>${esc(o)}</option>`).join('')}</select>`;
const tgl = (k, label, hint) => `<div class="set-row"><div class="set-row__text"><span class="k-field__label" id="p-${k}-l">${label}</span>${hint ? `<span class="k-field__hint">${hint}</span>` : ''}</div><button class="k-toggle" role="switch" aria-checked="${!!P(k)}" aria-labelledby="p-${k}-l" data-act="tgl" data-arg="${k}"></button></div>`;
const item = (icon, main, sub, aside) => `<li class="set-item"><span class="set-item__ic">${ic(icon)}</span><div class="min0"><div class="body-strong trunc">${main}</div>${sub ? `<div class="small muted trunc">${sub}</div>` : ''}</div><div class="set-item__aside">${aside || ''}</div></li>`;
const disc = (id, summary, inner) => `<details class="disc" data-d="${id}"${state.open[id] ? ' open' : ''}><summary>${ic('chevron')}${summary}</summary><div class="disc__body">${inner}</div></details>`;
const notice = (kind, icon, text) => `<div class="k-notice k-notice--${kind}">${ic(icon)}<span>${text}</span></div>`;
const busyBtn = (id, label, busyLabel, cls = 'k-btn--secondary') => `<button class="k-btn ${cls}" data-act="${id}"${state.busy[id] ? ' disabled' : ''}>${state.busy[id] ? busyLabel : label}</button>`;

const THEMES = [['light', 'Light', 'sun'], ['dark', 'Dark', 'moon'], ['system', 'System', 'monitor']];
const preview = t => `<span class="theme-prev" data-theme="${t}" aria-hidden="true"><i class="pv-side"></i><i class="pv-l1"></i><i class="pv-l2"></i><i class="pv-chip"></i></span>`;
const paletteCards = () => `<span class="k-field__label" id="pal-l">Palette</span><div class="theme-cards theme-cards--4" role="radiogroup" aria-labelledby="pal-l" data-note="palette">${PALETTES.map(([id, label]) => `<button class="theme-card" role="radio" aria-checked="${state.palette === id}" data-act="palette" data-arg="${id}">${preview(themeId(id, effectiveTheme()))}<span class="theme-card__label">${label}${state.palette === id ? ic('check', 'theme-card__check') : ''}</span></button>`).join('')}</div>`;
const secGeneral = () => [
  grp('Appearance', `<span class="k-field__label" id="mode-l">Mode</span><div class="theme-cards" role="radiogroup" aria-labelledby="mode-l" data-note="theme">${THEMES.map(([id, label, icon]) => `<button class="theme-card" role="radio" aria-checked="${state.theme === id}" data-act="theme" data-arg="${id}">${id === 'system' ? `<span class="theme-prev theme-prev--split" aria-hidden="true"><span data-theme="${themeId(state.palette, 'light')}"><i class="pv-side"></i><i class="pv-l1"></i></span><span data-theme="${themeId(state.palette, 'dark')}"><i class="pv-l1"></i><i class="pv-chip"></i></span></span>` : preview(themeId(state.palette, id))}<span class="theme-card__label">${ic(icon)}${label}${state.theme === id ? ic('check', 'theme-card__check') : ''}</span></button>`).join('')}</div>${paletteCards()}<span class="k-field__hint">Applies immediately. System follows your operating system; every palette has a dark and a light version.</span>`),
  grp('Notifications', `${tgl('notifyNeeds', 'Needs you', 'A permission, question, plan or review waits on you.')}${tgl('notifyPipeline', 'Pipeline finished', 'A pipeline task reaches Done.')}${tgl('notifyFailed', 'Failed runs', 'An agent or schedule ends with an error.')}${fld('p-channel', 'Channel', selp('channel', ['System notification', 'In-app only', 'System notification and in-app']))}`),
  grp('Updates', `<div class="set-row"><div class="set-row__text"><span class="k-field__label">Kontor <span class="mono">0.3.0</span></span><span class="k-field__hint">You have the latest version. Last checked 2 hours ago.</span></div>${busyBtn('check-update', 'Check now', 'Checking…')}</div>${tgl('autoUpdate', 'Check automatically', 'Kontor looks for a new version once a day.')}`),
  grp('Setup', `<div class="set-row"><div class="set-row__text"><span class="k-field__label">Setup wizard</span><span class="k-field__hint">Check Claude Code, hooks and GitHub again.</span></div>${btn('Run setup again', 'run-setup')}</div>`),
].join('');

const secAgents = () => [
  grp('Spawners', `<ul class="set-list" data-note="spawners">${item('bot', 'Claude Code · personal <span class="k-pill k-pill--idle">Default</span>', 'claude · ~/.claude', btn('Edit', 'stub', 'The spawner editor is not part of this click dummy.', 'k-btn--secondary k-btn--sm', 'pencil'))}${item('bot', 'Claude Code · work', 'claude · ~/.claude-work', btn('Edit', 'stub', 'The spawner editor is not part of this click dummy.', 'k-btn--secondary k-btn--sm', 'pencil'))}${item('bot', 'Ollama · qwen3', 'http://127.0.0.1:11434 · qwen3:32b', btn('Edit', 'stub', 'The spawner editor is not part of this click dummy.', 'k-btn--secondary k-btn--sm', 'pencil'))}</ul><div>${btn('Add spawner', 'stub', 'The spawner editor is not part of this click dummy.', 'k-btn--ghost', 'plus')}</div>`),
  grp('Also watch', `${tgl('watchCodex', 'Codex', 'Show Codex sessions from ~/.codex in Fleet.')}${tgl('watchGemini', 'Gemini', 'Show Gemini CLI sessions in Fleet.')}`),
  grp('Projects', `<ul class="set-list">${PROJECTS.map(p => item('folder', esc(p.id), `<span class="mono-small">${esc(p.path)}</span>`)).join('')}</ul><div>${btn('Add project', 'stub', 'The project picker is not part of this click dummy.', 'k-btn--ghost', 'plus')}</div>`),
  grp('System prompts', `<div class="stack-8">${[['promptPlan', 'Planning'], ['promptBuild', 'Building'], ['promptReview', 'Review']].map(([k, l]) => disc('d-' + k, l, `<textarea class="k-input k-textarea" id="p-${k}" data-pref="${k}" rows="4" aria-label="${l} system prompt">${esc(P(k))}</textarea>`)).join('')}</div>`),
  grp('Pipeline defaults', fld('p-stageTimeout', 'Stage timeout', selp('stageTimeout', ['15 minutes', '30 minutes', '60 minutes', '2 hours']), 'A stage that runs longer than this is stopped and marked failed.')),
].join('');

const secIntegrations = () => {
  const pat = P('ghSource') === 'Personal access token';
  return [
    grp('GitHub', `${fld('p-ghSource', 'Token source', selp('ghSource', ['GitHub CLI (gh auth token)', 'Personal access token']))}
      ${pat ? fld('p-ghToken', 'Personal access token', inp('ghToken', { type: 'password', mono: true, ph: 'ghp_…' }), 'Needs the repo and read:org scopes. Kontor stores it in the macOS keychain.') : ''}
      ${pat && !P('ghToken') ? notice('danger', 'alert', 'No token yet. Paste a personal access token, or switch to GitHub CLI and run <code class="mono-small">gh auth login</code>.') : notice('success', 'checkCircle', `Signed in as <strong>@you</strong> via ${pat ? 'a personal access token' : 'gh'} · <span class="mono">${ghTracked()}</span> repositories`)}
      ${fld('p-ghExclude', 'Exclude repositories', inp('ghExclude', { mono: true, ph: 'owner/repo, owner/*' }), 'Kontor tracks every repository you are involved in. Exclude <code class="mono-small">owner/repo</code> or <code class="mono-small">owner/*</code>.')}
      ${disc('d-ghAdvanced', 'Advanced', fld('p-ghBase', 'Base URL', inp('ghBase', { mono: true }), 'Change this only for GitHub Enterprise Server.'))}`, ' data-note="gh-settings"'),
    grp('Claude Code hooks', `${notice('success', 'checkCircle', 'Connected. 2 hooks installed in <span class="mono-small">~/.claude/settings.json</span>.')}<div>${busyBtn('reinstall', 'Reinstall hooks', 'Reinstalling…')}</div>`, ' data-note="hooks"'),
    grp('Obsidian', `${fld('p-obsUrl', 'Vault URL', inp('obsUrl', { mono: true }), 'The Local REST API plugin address.')}${fld('p-obsKey', 'API key', inp('obsKey', { type: 'password', mono: true }))}`),
    grp('Tracker', fld('p-tracker', 'Issue tracker', selp('tracker', ['GitHub Issues', 'Linear', 'None']), 'Pipeline tasks can sync with this tracker.')),
    grp('Plugins', `${tgl('plugCtx', 'Docs lookup', 'Library documentation for agents through MCP.')}${tgl('plugGit', 'Git helpers', 'Branch and worktree tools for pipeline tasks.')}${tgl('plugSlack', 'Slack notifier', 'Post finished and failed runs to a channel.')}`),
    grp('Applications', `<ul class="set-list">${item('laptop', 'Menu bar app', 'Running · version 0.3.0', '<span class="k-pill k-pill--working">Running</span>')}${item('terminal', 'Browser tab', 'http://127.0.0.1:13120', btn('Open', 'stub', 'Opens the dashboard in your browser.', 'k-btn--secondary k-btn--sm', 'ext'))}</ul>`),
    grp('Memory', `<div class="set-row"><div class="set-row__text"><span class="k-field__label">Shared memory</span><span class="k-field__hint"><span class="mono">3</span> spaces across your projects.</span></div>${btn('Open memory', 'stub', 'Memory opens as its own page in the app.', 'k-btn--secondary', 'db')}</div>`),
  ].join('');
};

const secAccess = () => [
  grp('MCP keys', `<ul class="set-list" data-note="keys">${state.keys.map(k => item('key', esc(k.name), `Created ${esc(k.created)}`, `<span class="k-pill k-pill--idle">${esc(k.role)}</span>${btn('Revoke', 'revoke', k.id, 'k-btn--ghost k-btn--sm')}`)).join('')}</ul>
    ${state.newKey ? notice('info', 'info', `Copy this key now. Kontor shows it once: <code class="mono-small">${esc(state.newKey)}</code>`) : ''}
    <div>${btn('New key', 'new-key', undefined, 'k-btn--secondary', 'plus')}</div>
    ${fld('p-keyExpiry', 'Key expiry', selp('keyExpiry', ['Never', '30 days', '90 days', '1 year']), 'New keys stop working after this time.')}`),
  grp('Grants', state.grants.length ? `<ul class="set-list">${state.grants.map(g => item('shield', `<span class="mono">${esc(g.rule)}</span>`, esc(g.scope), `<button class="k-btn k-btn--ghost k-btn--icon k-btn--sm" data-act="rm-grant" data-arg="${g.id}" aria-label="Remove grant ${esc(g.rule)}">${ic('trash')}</button>`)).join('')}</ul>` : '<p class="body soft">No grants. Agents ask before they use a tool.</p>'),
  grp('Saved permissions', state.perms.length ? `<ul class="set-list">${state.perms.map(p => item('folder', esc(p.project), `<span class="mono">${p.count}</span> saved ${p.count === 1 ? 'answer' : 'answers'}`, btn('Reset', 'rm-perm', p.id, 'k-btn--secondary k-btn--sm'))).join('')}</ul>` : '<p class="body soft">No saved permissions. Kontor asks each time.</p>'),
  grp('Remotes', `<ul class="set-list">${state.remotes.map(r => item('smartphone', esc(r.name), esc(r.note), btn('Revoke', 'rm-remote', r.id, 'k-btn--ghost k-btn--sm'))).join('')}</ul><div>${btn('Pair a device', 'stub', 'Pairing shows a QR code in the app.', 'k-btn--secondary', 'plus')}</div>`),
].join('');

const RAW = [
  ['Exclude repositories', 'github.exclude', () => state.saved.ghExclude],
  ['Token source', 'github.tokenSource', () => state.saved.ghSource.startsWith('GitHub CLI') ? 'gh' : 'pat'],
  ['Check for updates', 'update.auto', () => String(state.saved.autoUpdate)],
  ['Stage timeout', 'pipeline.stageTimeoutSeconds', () => String(parseInt(state.saved.stageTimeout, 10) * (state.saved.stageTimeout.includes('hour') ? 3600 : 60))],
  ['Preview features', 'preview.enabled', () => String(state.saved.previewFeatures)],
  ['Server port', 'server.port', () => state.saved.port],
];
const secAdvanced = () => [
  notice('info', 'alert', 'These settings are for troubleshooting. A wrong value can stop Kontor from starting; Restart server applies them.'),
  grp('Preview features', tgl('previewFeatures', 'Preview features', 'Turns on screens that are still being built. They can change or disappear.')),
  grp('Server', `${fld('p-port', 'Port', inp('port', { mono: true }), 'Kontor only listens on 127.0.0.1. Changing the port needs a restart.')}${fld('p-dataDir', 'Data folder', inp('dataDir', { mono: true }))}<div>${busyBtn('restart', 'Restart server', 'Restarting…')}</div>`),
  grp('Raw keys', `<table class="tbl tbl--raw" data-note="raw"><thead><tr><th scope="col">Setting</th><th scope="col">Key</th><th scope="col">Value</th></tr></thead><tbody>${RAW.map(([l, k, v]) => `<tr><td>${l}</td><td class="mono-small muted">${k}</td><td class="mono-small">${esc(v())}</td></tr>`).join('')}</tbody></table>`),
].join('');
const SUBS = {
  general: ['Appearance', 'Notifications', 'Updates', 'Setup'],
  agents: ['Spawners', 'Also watch', 'Projects', 'System prompts', 'Pipeline defaults'],
  integrations: ['GitHub', 'Claude Code hooks', 'Obsidian', 'Tracker', 'Plugins', 'Applications', 'Memory'],
  access: ['MCP keys', 'Grants', 'Saved permissions', 'Remotes'],
  advanced: ['Preview features', 'Server', 'Raw keys'],
};
let subPin = null;
const syncSub = () => {
  const pane = $('#set-pane'); if (!pane) return;
  const gs = $$('.grp[id]', pane); if (!gs.length) return;
  const jump = $('.set-jump', pane), top = pane.getBoundingClientRect().top + (jump ? jump.offsetHeight : 0) + 32;
  let cur = gs[0].id;
  gs.forEach(g => { if (g.getBoundingClientRect().top <= top) cur = g.id; });
  if (pane.scrollTop > 0 && pane.scrollTop + pane.clientHeight >= pane.scrollHeight - 2) cur = gs[gs.length - 1].id;
  if (subPin && document.getElementById(subPin)) cur = subPin;
  $$('[data-act="sub"]').forEach(b => {
    const on = b.dataset.arg === cur;
    if (b.classList.contains('k-chip')) b.setAttribute('aria-pressed', on); else if (on) b.setAttribute('aria-current', 'location'); else b.removeAttribute('aria-current');
  });
  const chip = jump && jump.querySelector('[aria-pressed="true"]');
  if (chip && jump.offsetHeight) { const jr = jump.getBoundingClientRect(), cr = chip.getBoundingClientRect(); if (cr.left < jr.left || cr.right > jr.right) jump.scrollLeft += cr.left - jr.left - 16; }
};
const clearPin = () => { if (subPin) { subPin = null; syncSub(); } };
document.addEventListener('wheel', clearPin, { passive: true });
document.addEventListener('touchstart', clearPin, { passive: true });
const SEC_VIEWS = { general: secGeneral, agents: secAgents, integrations: secIntegrations, access: secAccess, advanced: secAdvanced };

const dirtyNote = () => { const sec = state.settings.section, n = dirtyKeys(sec).length; return n ? `${n} unsaved ${n === 1 ? 'change' : 'changes'} in ${SECTIONS.find(s => s.id === sec).label}` : 'All changes saved'; };
const settingsDialog = () => {
  const sec = state.settings.section, n = dirtyKeys(sec).length;
  return dlg(`${dlgHead('Settings')}
    <div class="k-dialog__body set-body">
      <nav class="k-nav set-nav" aria-label="Settings sections" data-note="set-nav">${SECTIONS.map(s => `<button class="k-nav__item" data-act="section" data-arg="${s.id}"${sec === s.id ? ' aria-current="page" data-autofocus' : ''}>${ic(s.icon)}<span>${s.label}</span><i class="dirty-dot" data-dirty="${s.id}"${dirtyKeys(s.id).length ? '' : ' hidden'} role="img" aria-label="Unsaved changes"></i></button>${sec === s.id ? `<div class="set-sub" role="group" aria-label="${s.label} groups">${SUBS[s.id].map(t => `<button class="k-nav__item" data-act="sub" data-arg="s-${slugify(t)}">${esc(t)}</button>`).join('')}</div>` : ''}`).join('')}</nav>
      <div class="set-pane" data-sk="settings-pane" id="set-pane" tabindex="-1"><div class="set-jump" role="group" aria-label="Jump to group">${SUBS[sec].map(t => `<button class="k-chip" data-act="sub" data-arg="s-${slugify(t)}" aria-pressed="false">${esc(t)}</button>`).join('')}</div>${SEC_VIEWS[sec]()}</div>
    </div>
    <div class="k-dialog__foot set-foot"><span class="small muted grow" id="dirty-note" aria-live="polite">${dirtyNote()}</span><button class="k-btn k-btn--ghost" id="discard-btn" data-act="discard"${n ? '' : ' disabled'}>Discard changes</button><button class="k-btn k-btn--primary" id="save-btn" data-act="save"${n ? '' : ' disabled'}>Save changes</button></div>`, 'dlg--settings');
};

const renderLayer = () => {
  const d = state.dialog;
  $('#layer').innerHTML = state.settings.open ? settingsDialog()
    : !d ? ''
    : d.type === 'new-agent' ? newAgentDialog(d)
    : d.type === 'plan' ? planDialog()
    : d.type === 'palette' ? paletteDialog()
    : formDialog(d);
};
