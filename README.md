# cc-session-search

A CLI to search past Claude Code conversations.

## Install

macOS and Linux (x86_64 and arm64):

```bash
curl -fsSL https://raw.githubusercontent.com/Suntory-N-Water/cc-session-search/main/install.sh | sh
```

This downloads a prebuilt binary to `~/.local/bin`. Set `INSTALL_DIR` to change the directory, or `VERSION` to install a specific version:

```bash
curl -fsSL https://raw.githubusercontent.com/Suntory-N-Water/cc-session-search/main/install.sh | INSTALL_DIR="$HOME/bin" VERSION=v0.1.0 sh
```

If you have Go, you can build it from source instead:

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
