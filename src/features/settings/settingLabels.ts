export interface SettingLabel {
  label: string
  help: string
}

export const PREVIEW_FEATURES_KEY = 'features.preview'
export const PRERELEASE_KEY = 'updates.prerelease'
export const SKIPPED_KEY = 'updates.skipped'

export const SETTING_LABELS: Readonly<Record<string, SettingLabel>> = {
  [PREVIEW_FEATURES_KEY]: {
    label: 'Preview features',
    help: 'Turns on features that may change or go away.',
  },
  'appearance.mode': { label: 'Mode', help: 'Dark, light, or as your operating system.' },
  'appearance.palette': { label: 'Palette', help: 'The colours of the interface.' },
  'workspace.layout': { label: 'Pages and tiles', help: 'The Ops board and your own pages.' },
  'usage.budget.session': { label: 'Token budget for 5 hours', help: 'What the usage bar is measured against. It stops nothing.' },
  'usage.budget.weekly': { label: 'Token budget for 7 days', help: 'What the usage bar is measured against. It stops nothing.' },
  'updates.check': {
    label: 'Check for updates',
    help: 'Asks GitHub once a day whether a new Kontor release exists. GitHub sees your IP address and Kontor version.',
  },
  [PRERELEASE_KEY]: {
    label: 'Beta: release candidates',
    help: 'Offers release candidates before the final release. They may have bugs. Turn it off to get only full releases again.',
  },
  [SKIPPED_KEY]: {
    label: 'Skipped version',
    help: 'The version you chose to skip. Kontor does not announce it at the top; the next one it does.',
  },
  'git.followPullRequests': {
    label: 'Follow pull requests of finished tasks',
    help: 'Every five minutes. If the checks fail or someone on the repository asks for changes, the task goes back to its agent. After five times Kontor asks you. Only where Kontor may push (git.allowPush). Uses tokens.',
  },
  'notify.needsYou': {
    label: 'Something needs you',
    help: 'A permission, a question, a plan to review, or a task on hold.',
  },
  'notify.taskFailed': {
    label: 'A task failed',
    help: 'Also when a budget or a time limit stopped it.',
  },
  'notify.taskFinished': {
    label: 'A task finished',
    help: 'Also a run that a schedule started.',
  },
  'notify.desktop': {
    label: 'On this computer',
    help: 'A notification of the operating system on the computer Kontor runs on, without an open browser.',
  },
  'notify.webhook': {
    label: 'Webhook',
    help: 'Kontor posts a short JSON message to your URL. The format fits Slack incoming webhooks.',
  },
}
