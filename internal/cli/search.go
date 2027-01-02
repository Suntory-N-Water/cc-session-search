package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/suise-dev/cc-session-search/internal/session"
)

const (
	defaultLimit      = 10
	defaultPerSession = 3
)

func runSearch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("search", flag.ContinueOnError)
	project := flags.String("project", "", "only search this project (directory name or path, such as . for the current directory)")
	role := flags.String("role", "", "only search messages from this speaker: user or claude")
	limit := flags.Int("limit", defaultLimit, "maximum number of sessions")
	perSession := flags.Int("per-session", defaultPerSession, "maximum number of messages to show for each session")
	tools := flags.Bool("tools", false, "also search tool inputs, such as executed commands")
	subagents := flags.Bool("subagents", false, "also search subagent conversations")
	asJSON := flags.Bool("json", false, "output as JSON")

	terms, err := parseArgs(flags, args, "search [flags] <term>...", stdout)
	if err != nil {
		return err
	}
	if len(terms) == 0 || slices.Contains(terms, "") {
		return fmt.Errorf("%w: a search term is required", errUsage)
	}
	if *limit < 1 || *perSession < 1 {
		return fmt.Errorf("%w: --limit and --per-session must be at least 1", errUsage)
	}
	speaker := session.Speaker(*role)
	if !slices.Contains([]session.Speaker{session.SpeakerAny, session.SpeakerUser, session.SpeakerClaude}, speaker) {
		return fmt.Errorf("%w: --role must be user or claude", errUsage)
	}
	if *project, err = resolveProject(*project); err != nil {
		return err
	}

	root, err := projectsDir()
	if err != nil {
		return err
	}
	result, err := session.Search(ctx, root, session.SearchOptions{
		Terms:            terms,
		Project:          *project,
		Speaker:          speaker,
		Limit:            *limit,
		PerSession:       *perSession,
		IncludeTools:     *tools,
		IncludeSubagents: *subagents,
		ExcludeSessionID: os.Getenv("CLAUDE_CODE_SESSION_ID"),
	})
	if err != nil {
		return err
	}

	for _, fileErr := range result.FileErrors {
		fmt.Fprintf(stderr, "warning: skipped unreadable log: %v\n", fileErr)
	}
	if *asJSON {
		return writeJSON(stdout, struct {
			TotalSessions int                  `json:"total_sessions"`
			TotalMessages int                  `json:"total_messages"`
			Sessions      []session.Group      `json:"sessions"`
			Alternatives  session.Alternatives `json:"alternatives,omitzero"`
		}{
			TotalSessions: result.TotalSessions,
			TotalMessages: result.TotalHits,
			Sessions:      result.Sessions,
			Alternatives:  result.Alternatives,
		})
	}
	if result.TotalHits == 0 {
		return writeAlternatives(stdout, result.Alternatives)
	}

	return writeSessions(stdout, result)
}

// resolveProject は--projectに渡されたパスを、ログに記録される実体の絶対パスに直す。
// パスではないディレクトリ名は、そのまま返す。
func resolveProject(project string) (string, error) {
	isRelative := project == "." || project == ".." ||
		strings.HasPrefix(project, "./") || strings.HasPrefix(project, "../")
	if !isRelative && !filepath.IsAbs(project) {
		return project, nil
	}

	path, err := filepath.Abs(project)
	if err != nil {
		return "", fmt.Errorf("resolving --project: %w", err)
	}
	// 削除済みのプロジェクトも検索できるよう、実体を調べられないときは元のパスを使う。
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}

	return path, nil
}

// writeSessions は検索結果を、会話ごとに空行で区切って出力する。
func writeSessions(w io.Writer, result session.SearchResult) error {
	var b strings.Builder
	for _, s := range result.Sessions {
		// 会話の途中で作業ディレクトリが変わることがあるため、最も新しい発言のものを表示する。
		fmt.Fprintf(&b, "%s  (%s)\n  session: %s\n", s.Hits[0].Project, count(s.Total, "message"), s.SessionID)
		for _, hit := range s.Hits {
			fmt.Fprintf(
				&b,
				"  %s  %s  id: %s\n    %s\n",
				hit.Time.Local().Format(time.DateTime),
				roleLabels[hit.Role],
				hit.ID,
				hit.Snippet,
			)
		}
		if more := s.Total - len(s.Hits); more > 0 {
			fmt.Fprintf(&b, "  +%d more\n", more)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(
		&b,
		"Showing %d of %s (%s)\n",
		len(result.Sessions),
		count(result.TotalSessions, "session"),
		count(result.TotalHits, "message"),
	)

	_, err := io.WriteString(w, b.String())
	return err
}

// writeAlternatives は0件だったことと、別の探し方で見つかる件数を出力する。
func writeAlternatives(w io.Writer, alternatives session.Alternatives) error {
	var b strings.Builder
	b.WriteString("No messages found\n")
	if n := alternatives.ToolHits; n > 0 {
		fmt.Fprintf(&b, "With --tools: %s\n", count(n, "message"))
	}
	if n := alternatives.SplitSessions; n > 0 {
		fmt.Fprintf(&b, "With one term at a time: %s containing all terms in separate messages\n", count(n, "session"))
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// count は件数に単位を付け、1件でなければ複数形にする。
func count(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}

	return fmt.Sprintf("%d %ss", n, unit)
}
