# Agent Preferences

<!-- Add preferences as stated: code style, verbosity, workflow -->

- **[workflow/pr]** PRs that are not 100% final MUST be created as Draft (`gh pr create --draft`) — non-negotiable default. Mark ready (`gh pr ready`) only once final. Moreover: never create a PR before its self-review is complete. (2026-06-12)
- **[workflow/solutions]** Within the requested scope, prefer the complete solution now over "minimal now, extend later". Deferrals need a concrete reason (cost, risk), never convenience; this is not licence for speculative work outside the scope. (2026-10-19)
- **[workflow/release]** Releases should not need a step by the user beyond the merge: no manual tagging. Merge a release PR only on their word (ADR-0028). (2026-12-26)
