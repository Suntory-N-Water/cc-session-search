# cc-session-search

## 0.1.0

### Minor Changes

- b7449da: Provide prebuilt binaries for macOS and Linux, and an install script that does not require Go.

### Patch Changes

- 6b5fdb1: Redact more secrets, such as `SECRET_KEY_BASE=` and URL passwords with symbols, without hiding ordinary phrases. Also find messages sent while Claude was working, and support `CLAUDE_CONFIG_DIR`, symlinked log directories, and relative paths in `--project`.
