// GitHubView loads lazily from App.vue; this barrel stays free of it so importing the count never pulls the view.
export { useGitHubFresh, useGitHubInbox } from './useGitHubInbox'
