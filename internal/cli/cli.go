// Package cli はコマンドライン引数を解析し、検索と表示の結果を出力する。
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/suise-dev/cc-session-search/internal/session"
)

const usage = `Search past Claude Code conversations.

Usage:
  cc-session-search <command> [flags]

Commands:
  search <term>...   Find messages containing all terms, grouped by session, newest first
  show <id>          Show a message from the search results with its surrounding conversation
  version            Print the version

Examples:
  cc-session-search search hydration error
  cc-session-search search --project my-app --limit 5 "build failed"
  cc-session-search search --role user deploy
  cc-session-search show 01234567-89ab-cdef-0123-456789abcdef

Strings that look like secrets are replaced with ***.
Use "cc-session-search <command> --help" for the flags of a command.
`

// 終了コード。
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// errUsage は引数の指定が誤っていることを表す。
var errUsage = errors.New("invalid arguments")

// roleLabels は発言の種類の表示名。
var roleLabels = map[session.Role]string{
	session.RoleUser:        "User",
	session.RoleAssistant:   "Claude",
	session.RoleTool:        "Tool",
	session.RoleAgentPrompt: "Subagent prompt",
}

// Run はサブコマンドを実行し、終了コードを返す。
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	err := runCommand(ctx, args, stdout, stderr)
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return exitOK
	case errors.Is(err, errUsage):
		fmt.Fprintf(stderr, "error: %v\nRun \"cc-session-search --help\" for usage.\n", err)
		return exitUsage
	default:
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitError
	}
}

func runCommand(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		_, err := io.WriteString(stdout, usage)
		return err
	}

	switch args[0] {
	case "search":
		return runSearch(ctx, args[1:], stdout, stderr)
	case "show":
		return runShow(ctx, args[1:], stdout)
	case "version", "--version":
		_, err := fmt.Fprintln(stdout, version())
		return err
	case "help", "-h", "--help":
		_, err := io.WriteString(stdout, usage)
		return err
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
}

// version はgo buildが実行ファイルに埋め込んだバージョンを返す。
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}

	return info.Main.Version
}

// projectsDir はClaude Codeがセッションログを保存するディレクトリを返す。
func projectsDir() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "projects"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding home directory: %w", err)
	}

	return filepath.Join(home, ".claude", "projects"), nil
}

// parseArgs はオプションを解析し、オプション以外の引数を返す。synopsisは--helpの先頭に表示する。
//
// 標準のflagは、オプション以外の引数が出てくると解析をやめる。
// 「search 語 --limit 5」のように後ろに書いたオプションも読めるよう、引数を1つ取り出すたびに解析し直す。
func parseArgs(flags *flag.FlagSet, args []string, synopsis string, stdout io.Writer) ([]string, error) {
	// 解析に失敗したときのメッセージはRunが出力するため、FlagSetには出力させない。
	flags.SetOutput(io.Discard)

	positional := []string{}
	for {
		err := flags.Parse(args)
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(stdout, "Usage:\n  cc-session-search %s\n\nFlags:\n", synopsis)
			flags.SetOutput(stdout)
			flags.PrintDefaults()
			return nil, err
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errUsage, err)
		}

		rest := flags.Args()
		if len(rest) == 0 {
			return positional, nil
		}

		// 「--」より後ろは、「-」で始まっていてもオプションとして扱わない。
		parsed := len(args) - len(rest)
		if parsed > 0 && args[parsed-1] == "--" {
			return append(positional, rest...), nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

// writeJSON はvをインデント付きのJSONで出力する。
func writeJSON(w io.Writer, v any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false) // 「<」や「&」を読める文字のまま出力する

	return encoder.Encode(v)
}
