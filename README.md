# cc-session-search

A CLI to search past Claude Code conversations.

## Install

```bash
go install github.com/Suntory-N-Water/cc-session-search/cmd/cc-session-search@latest
```

To let Claude search on its own, install the skill as well:

```bash
npx skills add Suntory-N-Water/cc-session-search
```

## Usage

```bash
cc-session-search search <term>...    # Search conversations
cc-session-search show <id>           # Read the conversation around a result
```

## License

[MIT](LICENSE)
