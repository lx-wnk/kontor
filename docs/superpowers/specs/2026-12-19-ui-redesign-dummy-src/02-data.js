/* ---------- Sample data ---------- */
const PROJECTS = [
  { id: 'kontor', path: '~/code/kontor' },
  { id: 'ops-scripts', path: '~/code/ops-scripts' },
  { id: 'acp-go-sdk', path: '~/code/acp-go-sdk' },
  { id: 'homepage', path: '~/code/homepage' },
];
const PROJECT_IDS = PROJECTS.map(p => p.id);
const projectPath = id => (PROJECTS.find(p => p.id === id) || {}).path || '~/code/' + id;
const SPAWNERS = ['Claude Code · personal', 'Claude Code · work', 'Ollama · qwen3'];

const KIND = { mac: { icon: 'laptop' }, remote: { icon: 'radio' }, cloud: { icon: 'cloud' } };
const STATUS_LABEL = { working: 'Working', waiting: 'Needs you', idle: 'Idle', error: 'Failed' };
const STATUS_ORDER = { waiting: 0, working: 1, error: 2, idle: 3 };

const A = (id, project, title, kind, where, st, doing, cost, model, age, need) =>
  ({ id, project, title, kind, where, st, doing, cost, model, age, need });
const AGENTS = [
  A('a1', 'kontor', 'feat/github-all-repos', 'mac', 'This Mac', 'working', 'Edit server/internal/api/github/handler.go', 4.12, 'Sonnet 5.5', '38 min'),
  A('a2', 'kontor', 'fix/hooks-install', 'mac', 'This Mac', 'waiting', 'Wants to run: Bash rm -rf build/', 1.37, 'Sonnet 5.5', '14 min', 'n-perm'),
  A('a3', 'kontor', 'Settings IA', 'mac', 'This Mac', 'waiting', 'Plan ready for review', 2.90, 'Opus 4.7', '52 min', 'n-plan'),
  A('a4', 'kontor', 'refactor/design-tokens', 'mac', 'Ollama · qwen3', 'working', 'Run pnpm typecheck', 0, 'qwen3:32b', '21 min'),
  A('a5', 'acp-go-sdk', 'fix/flaky-stream-test', 'mac', 'This Mac', 'working', 'Run go test -race ./...', 6.45, 'Sonnet 5.5', '1 h 05 min'),
  A('a6', 'acp-go-sdk', 'feat/session-resume', 'mac', 'This Mac', 'idle', 'Idle for 12 min', 3.02, 'Sonnet 5.5', '2 h'),
  A('a7', 'homepage', 'feat/dark-mode', 'mac', 'This Mac', 'idle', 'Idle for 25 min', 1.18, 'Sonnet 5.5', '3 h'),
  A('a8', 'homepage', 'copy/hero', 'mac', 'This Mac', 'idle', 'Idle for 41 min', 0.64, 'Haiku 4.8', '3 h'),
  A('a9', 'ops-scripts', 'lint-shell', 'mac', 'This Mac', 'idle', 'Idle for 1 h', 0.21, 'Haiku 4.8', '4 h'),
  A('a10', 'kontor', 'docs/readme-update', 'mac', 'This Mac', 'error', 'Tests failed: 3 failing in useFleet.spec.ts', 2.05, 'Sonnet 5.5', '1 h 20 min'),
  A('a11', 'kontor', 'chore/deps', 'mac', 'This Mac', 'idle', 'Idle for 2 h', 0.77, 'Haiku 4.8', '5 h'),
  A('a12', 'ops-scripts', 'backup-check', 'mac', 'Ollama · qwen3', 'working', 'Read scripts/backup.sh', 0, 'qwen3:32b', '9 min'),
  A('a13', 'acp-go-sdk', 'docs/readme', 'mac', 'This Mac', 'idle', 'Idle for 3 h', 0.35, 'Haiku 4.8', '6 h'),
  A('a14', 'homepage', 'perf/images', 'mac', 'This Mac', 'idle', 'Idle for 4 h', 0.52, 'Sonnet 5.5', '7 h'),
  A('a15', 'ops-scripts', 'rotate certs', 'remote', 'Remote control · iPhone', 'waiting', 'Asks: “Overwrite the existing keychain?”', 0.88, 'Sonnet 5.5', '27 min', 'n-ask'),
  A('a16', 'homepage', 'dark mode', 'remote', 'Remote control · iPad', 'working', 'Edit src/styles/tokens.css', 1.94, 'Sonnet 5.5', '17 min'),
  A('a17', 'kontor', 'mobile review', 'remote', 'Remote control · MacBook Air', 'idle', 'Idle for 33 min', 0.41, 'Haiku 4.8', '2 h'),
  A('a18', 'kontor', 'PR #591 review', 'cloud', 'Cloud · work account', 'waiting', 'Opened lx-wnk/kontor#591, waiting for your review', 3.66, 'Opus 4.7', '1 h 40 min', 'n-pr'),
  A('a19', 'acp-go-sdk', 'fix flaky stream test', 'cloud', 'Cloud · personal', 'working', 'Run go test -race ./...', 5.20, 'Sonnet 5.5', '44 min'),
  A('a20', 'homepage', 'refactor hero', 'cloud', 'Cloud · work account', 'idle', 'Idle for 12 min', 0.88, 'Sonnet 5.5', '2 h'),
  A('a21', 'kontor', 'cloud session import', 'cloud', 'Cloud · work account', 'working', 'Edit server/internal/api/cloudsessions/import.go', 2.31, 'Sonnet 5.5', '31 min'),
  A('a22', 'ops-scripts', 'rotate certs dry-run', 'cloud', 'Cloud · personal', 'idle', 'Idle for 2 h', 0.49, 'Haiku 4.8', '5 h'),
  A('a23', 'kontor', 'dependabot batch', 'cloud', 'Cloud · work account', 'idle', 'Idle for 3 h', 1.02, 'Sonnet 5.5', '6 h'),
];
const LIVE_IDS = ['a1', 'a16', 'a19', 'a4'];

/* Per-project transcript lines; the last line is built from the agent's own state. */
const TX = {
  kontor: [['Read', 'src/features/settings/settingLabels.ts'], ['Grep', '"SETTING_LABELS" in src'], ['Edit', 'src/features/settings/SettingsDialog.vue  +62 −14'], ['Bash', 'pnpm typecheck  (0 errors)']],
  'acp-go-sdk': [['Read', 'stream/reader.go'], ['Grep', '"flaky" in stream'], ['Edit', 'stream/reader_test.go  +21 −9'], ['Bash', 'go vet ./...  (ok)']],
  homepage: [['Read', 'src/styles/tokens.css'], ['Grep', '"--ink" in src'], ['Edit', 'src/components/Hero.astro  +18 −4'], ['Bash', 'pnpm build  (ok, 2.1 s)']],
  'ops-scripts': [['Read', 'scripts/rotate-certs.sh'], ['Grep', '"keychain" in scripts'], ['Edit', 'scripts/rotate-certs.sh  +12 −3'], ['Bash', 'shellcheck scripts/*.sh  (ok)']],
};
const TX_LAST = { working: 'Now', waiting: 'Waiting', idle: 'Idle', error: 'Error' };

/* What waits on the user. Each belongs to one agent. */
const NEEDS = [
  { id: 'n-perm', type: 'perm', agent: 'a2', icon: 'shield', title: 'Allow Bash command?', code: 'rm -rf build/', where: 'kontor · fix/hooks-install', loc: 'This Mac', locIcon: 'laptop', age: '2 min ago', short: 'a permission request', rowAction: 'Review request' },
  { id: 'n-ask', type: 'ask', agent: 'a15', icon: 'message', title: 'Overwrite the existing keychain?', where: 'ops-scripts · rotate certs', loc: 'Remote control · iPhone', locIcon: 'radio', age: '6 min ago', short: 'a question from your iPhone', rowAction: 'Answer', options: ['Overwrite', 'Keep existing', 'Create a new keychain'] },
  { id: 'n-plan', type: 'plan', agent: 'a3', icon: 'kanban', title: 'Plan ready: Settings IA', where: 'kontor · pipeline task', loc: 'This Mac', locIcon: 'laptop', age: '8 min ago', short: 'a plan to review', rowAction: 'Review plan' },
  { id: 'n-pr', type: 'pr', agent: 'a18', icon: 'pr', title: 'Review requested: lx-wnk/kontor#591', where: 'Settings: five sections instead of 22 · @mira', loc: 'GitHub', locIcon: 'pr', age: '12 min ago', short: 'a pull request to review', rowAction: 'Review PR' },
];
const PLAN_STEPS = [
  'Collapse the 22 settings sections into General, Agents, Integrations, Access and Advanced.',
  'Move Workflow patterns to Insights and fold the read-only Registry into the section it lists.',
  'Show raw setting keys only in Advanced, next to their labels.',
  'Save per section: one primary action, disabled until something changes.',
];

/* GitHub: every repository the user is involved in; rows from excluded repositories are hidden. */
const G = (id, cat, type, repo, n, title, author, upd, ci, rv, fresh, label) => ({ id, cat, type, repo, n, title, author, upd, ci, rv, fresh, label });
const GH = [
  G('g1', 'review', 'pr', 'lx-wnk/kontor', 591, 'Settings: five sections instead of 22', 'mira', '12 min ago', 'pass', 'requested', true),
  G('g2', 'review', 'pr', 'acme/billing-api', 1204, 'Retry idempotent charges on 409', 'jonas', '1 h ago', 'pend', 'requested', true),
  G('g3', 'review', 'pr', 'acme/design-tokens', 88, 'Add alpha line tokens', 'sofia', '3 h ago', 'pass', 'requested', false),
  G('g4', 'mine', 'pr', 'lx-wnk/kontor', 590, 'Cloud sessions: import by link', 'you', '5 min ago', 'fail', 'awaiting', true),
  G('g5', 'mine', 'pr', 'lx-wnk/acp-go-sdk', 142, 'Fix flaky stream test', 'you', '44 min ago', 'fail', 'awaiting', true),
  G('g6', 'mine', 'pr', 'lx-wnk/homepage', 77, 'Dark mode tokens', 'you', '2 h ago', 'pass', 'approved', false),
  G('g7', 'mine', 'pr', 'lx-wnk/ops-scripts', 31, 'Rotate certs script', 'you', '4 h ago', 'pend', 'awaiting', true),
  G('g8', 'mine', 'pr', 'acme/billing-api', 1198, 'Redact card numbers in logs', 'you', 'Yesterday', 'pass', 'changes', false),
  G('g9', 'assigned', 'issue', 'lx-wnk/kontor', 574, 'Cloud sessions never list remote-control sessions', 'mira', '1 h ago', null, null, true, 'bug'),
  G('g10', 'assigned', 'issue', 'lx-wnk/kontor', 569, 'Wizard re-check does not stop polling', 'you', '3 h ago', null, null, true, 'bug'),
  G('g11', 'assigned', 'issue', 'lx-wnk/acp-go-sdk', 139, 'Support session resume', 'lars', 'Yesterday', null, null, false, 'feature'),
  G('g12', 'assigned', 'issue', 'acme/billing-api', 1190, 'Webhook signature drift after rotation', 'jonas', 'Yesterday', null, null, true, 'bug'),
  G('g13', 'mention', 'pr', 'lx-wnk/homepage', 80, 'Hero copy for the Kontor page', 'mira', '2 h ago', 'pass', 'awaiting', false),
  G('g14', 'mention', 'issue', 'acme/design-tokens', 91, 'Contrast of ink-mute on surface-3', 'sofia', '2 days ago', null, null, true, 'a11y'),
];
const GH_FILTERS = [
  { id: 'review', label: 'Review requested', icon: 'hand' },
  { id: 'mine', label: 'Your pull requests', icon: 'pr' },
  { id: 'assigned', label: 'Assigned issues', icon: 'issue' },
  { id: 'mention', label: 'Mentioned', icon: 'user' },
  { id: 'all', label: 'All', icon: 'list' },
];
const GH_BASE_TRACKED = 37;
const GH_BASE_EXCLUDED = 2;
const CI = { pass: ['working', 'Checks passing', 'check'], fail: ['error', 'Failing', 'xCircle'], pend: ['idle', 'Pending', 'clock'] };
const RV = { requested: ['waiting', 'Review requested'], approved: ['working', 'Approved'], awaiting: ['idle', 'Awaiting review'], changes: ['info', 'Changes requested'] };

/* Pipeline */
const T = (id, col, title, project, prio, agent, st, need) => ({ id, col, title, project, prio, agent, st, need });
const COLS = [['backlog', 'Backlog'], ['ready', 'Ready'], ['plan', 'Plan review'], ['progress', 'In progress'], ['done', 'Done']];
const TASKS = [
  T('t1', 'backlog', 'Tracker sync for GitHub Issues', 'kontor', 'Medium', 'Not assigned', 'idle'),
  T('t2', 'backlog', 'Hub minimap labels', 'kontor', 'Low', 'Not assigned', 'idle'),
  T('t3', 'ready', 'Wizard re-check on focus', 'kontor', 'High', 'Claude Code · work', 'idle'),
  T('t4', 'ready', 'Rotate certs dry-run', 'ops-scripts', 'Medium', 'Claude Code · personal', 'idle'),
  T('t5', 'plan', 'Settings IA', 'kontor', 'High', 'Claude Code · work', 'waiting', 'n-plan'),
  T('t6', 'plan', 'Dark mode tokens', 'homepage', 'Medium', 'Claude Code · personal', 'working'),
  T('t7', 'progress', 'GitHub: track all repositories', 'kontor', 'High', 'Claude Code · work', 'working'),
  T('t8', 'progress', 'Fix flaky stream test', 'acp-go-sdk', 'High', 'Claude Code · personal', 'working'),
  T('t9', 'progress', 'Hero copy refresh', 'homepage', 'Low', 'Ollama · qwen3', 'idle'),
  T('t10', 'done', 'Cloud routines list', 'kontor', 'Medium', 'Claude Code · work', 'idle'),
  T('t11', 'done', 'Hooks installer', 'kontor', 'High', 'Claude Code · work', 'idle'),
  T('t12', 'done', 'Release notes script', 'kontor', 'Low', 'Claude Code · personal', 'idle'),
];
const OPEN_COLS = ['ready', 'plan', 'progress'];

/* Schedules */
const SCHEDULES = [
  { id: 's1', name: 'Morning PR triage', project: 'kontor', when: 'Weekdays 08:47', last: 'ok', lastAt: 'Today 08:47', next: 'Monday 08:47' },
  { id: 's2', name: 'Dependency audit', project: 'acp-go-sdk', when: 'Mondays 06:00', last: 'ok', lastAt: 'Dec 14, 06:00', next: 'Monday 06:00' },
  { id: 's3', name: 'Fleet health check', project: 'ops-scripts', when: 'Every 4 hours', last: 'fail', lastAt: 'Today 12:00', next: 'Today 16:00' },
  { id: 's4', name: 'Monthly cost report', project: 'kontor', when: 'First of the month, 09:00', last: 'ok', lastAt: 'Dec 1, 09:00', next: 'Jan 1, 09:00' },
];

/* Insights: cost per day Dec 5 to Dec 18; the last bar is today. */
const DAILY = [420, 150, 1260, 1480, 1720, 1390, 1010, 240, 180, 1540, 1830, 1960, 1890, 2108.2];
const DAILY_FIRST_DAY = 5;
const INSIGHT_SCALE = { all: 1, kontor: 0.46, 'acp-go-sdk': 0.21, homepage: 0.2, 'ops-scripts': 0.13 };
const TOOL_SEQS = [
  [['Read', 'Grep', 'Edit'], 412, '$3.18'],
  [['Read', 'Edit', 'Bash'], 336, '$2.74'],
  [['Grep', 'Read', 'Edit', 'Bash'], 281, '$4.05'],
  [['Bash', 'Read', 'Edit'], 197, '$2.31'],
  [['WebFetch', 'Read', 'Write'], 88, '$1.62'],
];

/* History */
const H = (title, project, kind, where, ended, cost, outcome) => ({ title, project, kind, where, ended, cost, outcome });
const HISTORY = [
  H('feat/hub-minimap', 'kontor', 'mac', 'This Mac', 'Today 11:42', 7.84, 'Finished'),
  H('Fix flaky stream test', 'acp-go-sdk', 'cloud', 'Cloud · personal', 'Today 10:15', 5.20, 'Finished'),
  H('rotate certs', 'ops-scripts', 'remote', 'Remote control · iPhone', 'Today 09:03', 1.12, 'Stopped'),
  H('chore/deps', 'kontor', 'mac', 'This Mac', 'Yesterday 18:05', 0.77, 'Finished'),
  H('refactor hero', 'homepage', 'cloud', 'Cloud · work account', 'Yesterday 16:40', 2.48, 'Finished'),
  H('docs/readme-update', 'kontor', 'mac', 'This Mac', 'Yesterday 15:12', 2.05, 'Failed'),
  H('backup-check', 'ops-scripts', 'mac', 'Ollama · qwen3', 'Yesterday 11:30', 0, 'Finished'),
  H('feat/session-resume', 'acp-go-sdk', 'mac', 'This Mac', 'Dec 16, 17:48', 9.31, 'Finished'),
  H('dark mode', 'homepage', 'remote', 'Remote control · iPad', 'Dec 16, 14:20', 3.07, 'Finished'),
  H('Cloud routines list', 'kontor', 'cloud', 'Cloud · work account', 'Dec 16, 09:55', 4.66, 'Finished'),
  H('lint-shell', 'ops-scripts', 'mac', 'This Mac', 'Dec 15, 16:02', 0.21, 'Finished'),
  H('hooks installer', 'kontor', 'mac', 'This Mac', 'Dec 15, 11:37', 6.12, 'Failed'),
  H('perf/images', 'homepage', 'mac', 'This Mac', 'Dec 14, 13:08', 1.43, 'Stopped'),
  H('release notes script', 'kontor', 'cloud', 'Cloud · personal', 'Dec 12, 10:21', 2.77, 'Finished'),
];

/* Know-how: notes from the Obsidian vault and the agents that read or wrote them.
   refs maps an agent id to 'read' or 'wrote'. Body lines: "## " heading, "- " list item, else a paragraph. */
const KH_FOLDERS = [['all', 'All notes', 'book'], ['projects', 'Projects', 'folder'], ['decisions', 'Decisions', 'checkCircle'], ['lessons', 'Lessons', 'alert'], ['runbooks', 'Runbooks', 'terminal']];
const KH = (id, folder, project, title, path, upd, refs, body, links) => ({ id, folder, project, title, path, upd, refs, body, links });
const KNOWHOW = [
  KH('kh1', 'projects', 'kontor', 'Kontor overview', 'Projects/kontor/Overview.md', '2 h ago', { a1: 'read', a3: 'read', a10: 'read', a21: 'wrote', a17: 'read' }, [
    'Kontor is a local dashboard for Claude Code agents. The Go server reads session logs and process data; the Vue app shows them.',
    '## Ground rules',
    '- The server binds to 127.0.0.1, never 0.0.0.0.',
    '- Every shared constant lives in exactly one place.',
    '- Docs change in the same pull request as the code.',
    '## Where things live',
    '- Server: server/internal/…',
    '- App: src/features/…',
  ], ['kh2', 'kh3', 'kh4']),
  KH('kh2', 'decisions', 'kontor', 'ADR-0021: list cloud sessions through the CLI', 'Projects/kontor/Decisions/ADR-0021.md', 'today', { a21: 'wrote', a18: 'read' }, [
    'Kontor asks the claude CLI for the list of claude.ai sessions instead of reading a token itself.',
    '## Why',
    '- The terms forbid collecting or storing claude.ai session tokens.',
    '- The CLI already holds the sign-in, per account.',
    '## Consequences',
    '- Listing costs no tokens: no prompt is sent.',
    '- Inside a Claude Code session the CLI refuses, so tests run outside one.',
  ], ['kh1']),
  KH('kh3', 'lessons', 'kontor', 'Run go vet module-wide', 'Lessons/go-vet-module-wide.md', 'yesterday', { a1: 'read', a10: 'wrote', a5: 'read' }, [
    'A narrow go test misses _test.go files in sibling packages that use a changed type.',
    '- Run go vet ./... in every module before you report done.',
  ], ['kh1']),
  KH('kh4', 'decisions', 'kontor', 'Design tokens: ink, brick, signal', 'Projects/kontor/Decisions/Design tokens.md', '3 days ago', { a4: 'wrote', a16: 'read', a7: 'read' }, [
    'Ink is the primary action. Brick marks where you are. Signal (gold) only ever means "needs you".',
    '- Text reaches 4.5:1 on every ground in every theme.',
    '- Palettes: Kontor, Graphite, Forest and Plum, each dark and light.',
  ], ['kh1']),
  KH('kh5', 'runbooks', 'ops-scripts', 'Rotate the signing certificates', 'Runbooks/rotate-certs.md', '1 week ago', { a15: 'read', a22: 'read' }, [
    'Run once a year, before the Developer ID certificate expires.',
    '- Export the new certificate with its intermediate.',
    '- Keep the existing keychain; create a new one only for a fresh machine.',
    '- Update the release secrets, then run a dry-run release.',
  ], []),
  KH('kh6', 'projects', 'acp-go-sdk', 'acp-go-sdk overview', 'Projects/acp-go-sdk/Overview.md', '4 days ago', { a5: 'read', a6: 'read', a19: 'read', a13: 'wrote' }, [
    'A Go SDK for the Agent Client Protocol. Kontor uses it to talk to ACP agents.',
    '- Every exported type has a test that round-trips its JSON.',
  ], ['kh7']),
  KH('kh7', 'lessons', 'acp-go-sdk', 'Flaky stream tests: drain the reader first', 'Lessons/flaky-stream.md', 'today', { a5: 'wrote', a19: 'read' }, [
    'The stream test failed one run in twenty because it closed the pipe before the reader drained it.',
    '- Wait for the reader goroutine before you assert.',
  ], ['kh6']),
  KH('kh8', 'projects', 'homepage', 'Homepage overview', 'Projects/homepage/Overview.md', '2 weeks ago', { a7: 'read', a8: 'read', a14: 'read', a16: 'read', a20: 'read' }, [
    'The Astro site. Tokens come from the Kontor design system.',
    '- Images go through the build pipeline, never straight into public/.',
  ], ['kh4']),
];

/* The Kontor session: one main session that can see and steer everything. */
const KS_SUGGEST = ['What needs me?', 'Stop the agents on homepage', 'Start an agent that fixes the failing tests', 'Summarise today'];
const KS_HELLO = 'I am your Kontor session. I see every agent, the pipeline, GitHub and your vault. Ask me to start, stop or answer agents, or to change a note.';

/* ---------- Routes, nav, sparring notes ---------- */
const NEW_AGENT = { label: 'New agent', icon: 'plus', act: 'dlg', arg: 'new-agent' };
const ROUTES = {
  zentrale: { title: 'Zentrale', primary: NEW_AGENT },
  fleet: { title: 'Fleet', primary: NEW_AGENT },
  knowhow: { title: 'Know-how', primary: { label: 'New note', icon: 'plus', act: 'ks-new-note', arg: '' } },
  github: { title: 'GitHub', primary: null },
  pipeline: { title: 'Pipeline', primary: { label: 'New task', icon: 'plus', act: 'dlg', arg: 'new-task' } },
  schedules: { title: 'Schedules', primary: { label: 'New schedule', icon: 'plus', act: 'dlg', arg: 'new-schedule' } },
  insights: { title: 'Insights', primary: null },
  history: { title: 'History', primary: null },
  setup: { title: 'Setup', primary: null },
  'ops-board': { title: 'Ops board', primary: NEW_AGENT },
};
const SECTIONS = [
  { id: 'general', label: 'General', icon: 'sliders' },
  { id: 'agents', label: 'Agents', icon: 'bot' },
  { id: 'integrations', label: 'Integrations', icon: 'plug' },
  { id: 'access', label: 'Access', icon: 'lock' },
  { id: 'advanced', label: 'Advanced', icon: 'wrench' },
];

const NOTES = {
  zentrale: [
    { sel: '[data-note="hero"]', at: 'tr', text: 'One question per screen: what needs me? Zentrale leads with that number instead of a wall of widgets. Replaces the old Mission home.' },
    { sel: '[data-note="ks-composer"]', at: 'tr', text: 'The main session is the first thing on Zentrale. Ask in words; the same session opens on every page with the button in the top bar or ⌘J.' },
    { sel: '#need-card', at: 'tr', text: 'Gold means only "needs you". Each item carries its own action, so you can allow, deny or answer without opening the session first.' },
    { sel: '[data-note-target="primary"]', at: 'tr', text: 'The page\'s one primary action is ink, not indigo. It is the highest-contrast thing on the screen and never takes a hue.' },
    { sel: '.k-nav__item[aria-current="page"]', at: 'r', text: 'Brick marks where you are: the nav marker, a selected chip. It is never a status and never a button fill.' },
    { sel: '#status', at: 'tl', text: 'The shell is exactly 100dvh: the document never scrolls, only this pane and the lists inside it. Fixes the stray page scroll of the old layout.' },
  ],
  fleet: [
    { sel: '[data-note="chips"]', at: 'tr', text: 'Fleet replaces Dashboard and Cloud sessions: one list, and the where-label is the only difference between local, remote-control and cloud.' },
    { sel: '[data-fk="nav-fleet"]', at: 'r', text: 'The gold count is the same Needs you number as on Zentrale, so the two screens can never disagree.' },
    { sel: '[data-note="row-remote"]', at: 'tr', text: 'Everything that runs on a PC via remote control is listed, next to local and cloud sessions. Replaces the cloud view that showed nothing.' },
    { sel: '[data-note="detail"]', at: 'tr', text: 'Details open in a panel inside the pane, not a modal, so the list keeps its place and filter.' },
    { sel: '[data-note="agent-kh"]', at: 'tr', text: 'Know-how this agent read or wrote. A note opens in Know-how; Ask Kontor session hands this agent to the main session.' },
    { sel: '[data-note="cloud-notice"]', at: 'tr', text: 'An empty-ish list says why and offers the one action that fills it, instead of a blank pane.' },
  ],
  knowhow: [
    { sel: '[data-note="kh-list"]', at: 'tr', text: 'Know-how is the vault, first class: projects, decisions, lessons and runbooks. Each row says how many agents use the note.' },
    { sel: '[data-note="kh-used"]', at: 'tr', text: 'Used by agents: who read or wrote this note. A row opens the agent in Fleet, where the same note is listed under Know-how.' },
    { sel: '[data-note="kh-edit"]', at: 'tr', text: 'Edit with Kontor session attaches the note to the main session. It proposes a change, and nothing is written until you apply it.' },
  ],
  dock: [
    { sel: '[data-note="ks-ctx"]', at: 'tl', text: 'The Kontor session is one main session on every page. Chips show what it is looking at; remove one to ask without it.' },
    { sel: '[data-note="ks-msgs"]', at: 'tl', text: 'Actions come back as cards with their own buttons, so you confirm before anything is stopped, started or written.' },
  ],
  github: [
    { sel: '[data-note="gh-head"]', at: 'tr', text: 'Kontor tracks every repository you are involved in. You exclude what you do not want; you no longer opt in repository by repository.' },
    { sel: '[data-note="chips"]', at: 'tr', text: 'Five chips replace the old tabs and filters: review requested, your pull requests, assigned, mentioned, all.' },
    { sel: '[data-note="gh-ci"]', at: 'tr', text: 'CI and review state are a word plus a colour, never a colour alone.' },
    { sel: '[data-note-target="gh-menu"]', at: 'tr', text: 'Exclude from the row itself. The rule lands in Settings › Integrations › GitHub, where you can edit it as text.' },
  ],
  pipeline: [
    { sel: '[data-note="board"]', at: 'tr', text: 'Five columns instead of eight stages. Cards are the same on every column; only the state changes.' },
    { sel: '[data-note="plan-card"]', at: 'tr', text: 'Gold appears only where a plan waits on you. Approve it from Zentrale or here.' },
    { sel: '[data-note-target="primary"]', at: 'tr', text: 'New task is the one primary action on this page.' },
  ],
  schedules: [
    { sel: '[data-note="sched-list"]', at: 'tr', text: 'Cron expressions are shown in words ("Weekdays 08:47"). The raw cron lives in the edit view.' },
    { sel: '[data-note-target="run-now"]', at: 'tr', text: 'Run now is secondary: nothing on this page competes with New schedule.' },
  ],
  insights: [
    { sel: '[data-note="kpis"]', at: 'tr', text: 'Numbers are display plus mono with one caption each. Tabular figures keep columns aligned.' },
    { sel: '[data-note="chart"]', at: 'tr', text: 'A plain HTML chart with a labelled axis. Hover or focus a bar for its exact value.' },
    { sel: '[data-note="tools"]', at: 'tr', text: 'Top tool sequences moved here from Settings › Workflow patterns: it is analysis, not configuration.' },
  ],
  history: [
    { sel: '[data-note="hist-search"]', at: 'tr', text: 'Search filters in place across title, project, where and outcome.' },
    { sel: '[data-note="hist-table"]', at: 'tr', text: 'Past sessions use the same where-label as Fleet, so a cloud run and a local run read alike.' },
  ],
  setup: [
    { sel: '[data-note="wiz-logo"]', at: 'tr', text: 'The mark appears at 96px only here, on the ground, never on a coloured block.' },
    { sel: '[data-note="wiz-steps"]', at: 'tr', text: 'The wizard checks itself and shows exactly one current step. Done steps say what was found, so you can trust them.' },
  ],
  'prefs-general': [
    { sel: '[data-note="set-nav"]', at: 'tr', text: '22 settings sections became 5. Appearance, notifications, updates and setup now live in General.' },
    { sel: '[data-note="theme"]', at: 'tr', text: 'Appearance is labelled in here instead of a lone sun icon in the corner. It applies immediately.' },
    { sel: '[data-note="palette"]', at: 'tr', text: 'Four palettes from the design system: Kontor, Graphite, Forest and Plum. Each has a dark and a light version, and every text colour passes 4.5:1 in all eight.' },
    { sel: '#save-btn', at: 'tr', text: 'Save is per section and disabled until something changed.' },
  ],
  'prefs-agents': [
    { sel: '[data-note="spawners"]', at: 'tr', text: 'Spawners, provider toggles, projects and system prompts are one section; before they were five.' },
  ],
  'prefs-integrations': [
    { sel: '[data-note="gh-settings"]', at: 'tr', text: 'GitHub: sign-in status first, exclusions second, the base URL hidden behind Advanced.' },
    { sel: '[data-note="hooks"]', at: 'tr', text: 'Claude Code hooks show their state in words with one action, instead of a separate page.' },
  ],
  'prefs-access': [
    { sel: '[data-note="keys"]', at: 'tr', text: 'MCP keys, grants, saved permissions and remotes are everything that decides who may do what.' },
  ],
  'prefs-advanced': [
    { sel: '[data-note="raw"]', at: 'tr', text: 'Raw setting keys appear only here, in mono, next to their labels. Everywhere else the UI says words.' },
  ],
};

/* Command palette entries */
const PALETTE = [
  { id: 'zentrale', label: 'Go to Zentrale', icon: 'home', go: 'zentrale' },
  { id: 'fleet', label: 'Go to Fleet', icon: 'fleet', go: 'fleet' },
  { id: 'knowhow', label: 'Go to Know-how', icon: 'book', go: 'knowhow' },
  { id: 'github', label: 'Go to GitHub', icon: 'pr', go: 'github' },
  { id: 'ks', label: 'Open Kontor session', icon: 'sparkle', ks: true },
  { id: 'pipeline', label: 'Go to Pipeline', icon: 'kanban', go: 'pipeline' },
  { id: 'schedules', label: 'Go to Schedules', icon: 'clock', go: 'schedules' },
  { id: 'insights', label: 'Go to Insights', icon: 'chart', go: 'insights' },
  { id: 'history', label: 'Go to History', icon: 'history', go: 'history' },
  { id: 'new-agent', label: 'New agent', icon: 'plus', dlg: 'new-agent' },
  { id: 'settings', label: 'Open settings', icon: 'gear', settings: 'general' },
  { id: 'setup', label: 'Run setup again', icon: 'terminal', go: 'setup' },
];
