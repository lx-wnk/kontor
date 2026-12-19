/* ---------- State: one plain object, snapshotted for hot reload ---------- */
const PREFS = {
  notifyNeeds: true, notifyPipeline: true, notifyFailed: false, channel: 'System notification', autoUpdate: true,
  watchCodex: true, watchGemini: false, stageTimeout: '30 minutes',
  promptPlan: 'You plan before you build. Read the task, list the files you will touch and the risks, and stop for review.',
  promptBuild: 'You implement the approved plan in small commits. Run the project gate commands before you report done.',
  promptReview: 'You review a diff for correctness, missing tests and unclear names. Do not edit files.',
  ghSource: 'GitHub CLI (gh auth token)', ghToken: '', ghExclude: 'acme/legacy, oss-mirror/*', ghBase: 'https://api.github.com',
  obsUrl: 'http://127.0.0.1:27123', obsKey: 'obsidian-local-key', tracker: 'GitHub Issues',
  plugCtx: true, plugSlack: false, plugGit: true,
  keyExpiry: '90 days',
  previewFeatures: false, port: '13120', dataDir: '~/Library/Application Support/Kontor',
};
const SECTION_KEYS = {
  general: ['notifyNeeds', 'notifyPipeline', 'notifyFailed', 'channel', 'autoUpdate'],
  agents: ['watchCodex', 'watchGemini', 'stageTimeout', 'promptPlan', 'promptBuild', 'promptReview'],
  integrations: ['ghSource', 'ghToken', 'ghExclude', 'ghBase', 'obsUrl', 'obsKey', 'tracker', 'plugCtx', 'plugSlack', 'plugGit'],
  access: ['keyExpiry'],
  advanced: ['previewFeatures', 'port', 'dataDir'],
};

const defaults = () => ({
  route: 'zentrale', theme: 'dark', palette: 'kontor', rail: false, notes: false, openNote: null,
  fleet: { filter: 'all', sel: null }, menu: null,
  resolved: {}, ov: {}, answer: { for: null, choice: null, text: '' },
  gh: { filter: 'all', busy: false },
  kh: { folder: 'all', sel: 'kh1', q: '' }, khEdits: {},
  ks: { open: false, ctx: [], draft: '', busy: false, msgs: [{ who: 'kontor', text: KS_HELLO }] },
  hist: { q: '' }, ins: { project: 'all' }, running: {}, ran: {},
  dialog: null, settings: { open: false, section: 'general' }, open: {}, busy: {},
  prefs: { ...PREFS }, saved: { ...PREFS },
  started: [], tasks: [], scheds: [], pages: [],
  keys: [
    { id: 'k1', name: 'Claude Code on this Mac', role: 'operator', created: 'Nov 3' },
    { id: 'k2', name: 'Obsidian plugin', role: 'viewer', created: 'Nov 19' },
    { id: 'k3', name: 'CI release bot', role: 'admin', created: 'Dec 2' },
  ],
  newKey: null,
  grants: [
    { id: 'r1', rule: 'Bash(git status)', scope: 'Allow in all projects' },
    { id: 'r2', rule: 'Edit(src/**)', scope: 'Allow in kontor' },
    { id: 'r3', rule: 'WebFetch', scope: 'Ask every time' },
  ],
  perms: [
    { id: 'p1', project: 'kontor', count: 6 },
    { id: 'p2', project: 'acp-go-sdk', count: 3 },
    { id: 'p3', project: 'homepage', count: 2 },
  ],
  remotes: [
    { id: 'm1', name: 'iPhone', note: 'Paired Nov 7 · last seen 6 min ago' },
    { id: 'm2', name: 'iPad', note: 'Paired Nov 21 · last seen 17 min ago' },
  ],
  wiz: { step: 2, results: { 1: 'Found Claude Code v2.1.270 at ~/.local/bin/claude' }, copied: false, checking: false },
});

let state = defaults();

/* ---------- Derived values ---------- */
const agents = () => [...state.started, ...AGENTS];
const statusOf = a => state.ov[a.id] || (a.need && state.resolved[a.need] ? 'working' : a.st);
const doingOf = a => state.ov[a.id] ? (state.ov[a.id] === 'working' ? 'Resumed by you' : 'Stopped by you') : a.need && state.resolved[a.need] ? 'Continuing after your answer' : a.doing;
const needOf = a => (a.need && !state.resolved[a.need] && !state.ov[a.id]) ? NEEDS.find(n => n.id === a.need) : null;
const openNeeds = () => NEEDS.filter(n => !state.resolved[n.id]);

const FLEET_FILTERS = [
  { id: 'all', label: 'All', icon: 'fleet', test: () => true },
  { id: 'needs', label: 'Needs you', icon: 'hand', test: a => statusOf(a) === 'waiting' },
  { id: 'mac', label: 'This Mac', icon: 'laptop', test: a => a.kind === 'mac' },
  { id: 'remote', label: 'Remote control', icon: 'radio', test: a => a.kind === 'remote' },
  { id: 'cloud', label: 'Cloud', icon: 'cloud', test: a => a.kind === 'cloud' },
];
const fleetCount = id => agents().filter(FLEET_FILTERS.find(f => f.id === id).test).length;
const fleetSorted = list => list.map((a, i) => [a, i]).sort((x, y) => STATUS_ORDER[statusOf(x[0])] - STATUS_ORDER[statusOf(y[0])] || x[1] - y[1]).map(x => x[0]);

/* GitHub exclusions come from the saved setting: owner/repo or owner/* */
const excludes = () => state.saved.ghExclude.split(',').map(s => s.trim()).filter(Boolean);
const isExcluded = repo => excludes().some(p => p.endsWith('/*') ? repo.startsWith(p.slice(0, -1)) : repo === p);
const ghItems = () => GH.filter(i => !isExcluded(i.repo));
const ghTracked = () => GH_BASE_TRACKED - (excludes().length - GH_BASE_EXCLUDED);
const ghFresh = () => ghItems().filter(i => i.fresh).length;
const ghCount = id => ghItems().filter(i => id === 'all' || i.cat === id).length;
const ghFailing = () => ghItems().filter(i => i.cat === 'mine' && i.ci === 'fail').length;

const tasks = () => [...state.tasks, ...TASKS];
const colOf = t => (t.need && state.resolved[t.need]) ? 'progress' : t.col;
const pipelineOpen = () => tasks().filter(t => OPEN_COLS.includes(colOf(t))).length;

const dirtyKeys = sec => SECTION_KEYS[sec].filter(k => state.prefs[k] !== state.saved[k]);
const dirtyTotal = () => SECTIONS.reduce((n, s) => n + dirtyKeys(s.id).length, 0);

/* ---------- Theme ---------- */
const lightQuery = window.matchMedia ? window.matchMedia('(prefers-color-scheme: light)') : null;
const effectiveTheme = () => state.theme === 'system' ? (lightQuery && lightQuery.matches ? 'light' : 'dark') : state.theme;
/* The design system names themes <palette>-<mode>; Kontor's own palette keeps the bare mode. */
const PALETTES = [['kontor', 'Kontor'], ['graphite', 'Graphite'], ['forest', 'Forest'], ['plum', 'Plum']];
const themeId = (palette, mode) => palette === 'kontor' ? mode : `${palette}-${mode}`;
const applyTheme = () => { document.documentElement.setAttribute('data-theme', themeId(state.palette, effectiveTheme())); };

/* ---------- Know-how ---------- */
const noteBody = n => [...n.body, ...(state.khEdits[n.id] || [])];
const noteById = id => KNOWHOW.find(n => n.id === id);
const notesOf = agentId => KNOWHOW.filter(n => n.refs[agentId]);
const khList = () => {
  const q = state.kh.q.trim().toLowerCase();
  return KNOWHOW.filter(n => (state.kh.folder === 'all' || n.folder === state.kh.folder) && (!q || (n.title + ' ' + n.path + ' ' + n.body.join(' ')).toLowerCase().includes(q)));
};
