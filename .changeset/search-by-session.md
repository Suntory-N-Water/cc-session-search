---
"cc-session-search": minor
---

Make search results easier to go through:

- Results are now grouped by session. `--limit` is the number of sessions (default 10), and the new `--per-session` is the number of messages shown for each one (default 3). The `--json` output has changed to match.
- Add `--role user` and `--role claude` to search only what you or Claude said.
- When nothing is found, show how many messages `--tools` would find, and how many sessions contain all the terms in separate messages.
- When you edited and resent a message, show only the last matching version.
- `--tools` no longer finds past runs of `cc-session-search search` itself.
