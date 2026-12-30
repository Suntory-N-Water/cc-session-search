---
"cc-session-search": patch
---

Redact more secrets, such as `SECRET_KEY_BASE=` and URL passwords with symbols, without hiding ordinary phrases. Also find messages sent while Claude was working, and support `CLAUDE_CONFIG_DIR`, symlinked log directories, and relative paths in `--project`.
