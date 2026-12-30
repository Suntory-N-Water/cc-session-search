# cc-session-search

A Go CLI, using only the standard library, that searches Claude Code session logs under `~/.claude/projects` (or `$CLAUDE_CONFIG_DIR/projects`). It is distributed as a single binary.

## Checks

- After changing Go code, run `make test` and `make lint`.
- After changing `.github/workflows/`, run `actionlint`, `ghasec --online`, and `zizmor .github/workflows`.
- After changing `install.sh`, run `shellcheck install.sh`.

## Conventions

- Write code comments and test names in Japanese. Write CLI output, `README.md`, `SKILL.md`, and changesets in English.
- Name tests after the condition and the expected result: `TestSearch_<条件>とき_<結果>こと`.
- Use only made-up values for secrets in tests.
- Pin GitHub Actions to a full commit SHA with the version in a trailing comment.

## Releases

- For any change that users will notice, add `.changeset/<name>.md`:

  ```markdown
  ---
  "cc-session-search": patch
  ---

  Describe the change for users.
  ```

- Do not edit the version in `package.json` or `CHANGELOG.md`, and do not create tags by hand. Merging the "Version Packages" pull request does all of this and publishes the binaries.
- `package.json` exists only for Changesets. Nothing is published to npm.

## Gotchas

- Session logs can contain secrets. Pass the full message text through `redact.Secrets` before cutting an excerpt or printing it. A token that has been cut in half is not detected.
- `install.sh` depends on the archive names and `checksums.txt` defined in `.goreleaser.yaml`. Change them together.
- `skills/cc-session-search/SKILL.md` is the skill shipped to users. Update it when commands or flags change.
- `CLAUDE.md` is a symlink to this file. Edit `AGENTS.md`.
