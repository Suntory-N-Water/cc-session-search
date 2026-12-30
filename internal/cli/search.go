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

	"github.com/Suntory-N-Water/cc-session-search/internal/session"
)

const defaultLimit = 20

func runSearch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("search", flag.ContinueOnError)
	project := flags.String("project", "", "only search this project (directory name or path, such as . for the current directory)")
	limit := flags.Int("limit", defaultLimit, "maximum number of results")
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
	if *limit < 1 {
		return fmt.Errorf("%w: --limit must be at least 1", errUsage)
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
		Limit:            *limit,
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
			Total int           `json:"total"`
			Hits  []session.Hit `json:"hits"`
		}{
			Total: result.Total,
			Hits:  append([]session.Hit{}, result.Hits...), // 0件のときに、nullではなく[]を出力する
		})
	}

	return writeHits(stdout, result)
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

// writeHits は検索結果を、1件ずつ空行で区切って出力する。
func writeHits(w io.Writer, result session.SearchResult) error {
	for _, hit := range result.Hits {
		_, err := fmt.Fprintf(
			w,
			"%s  %s  %s\n  session: %s\n  id: %s\n  %s\n\n",
			hit.Time.Local().Format(time.DateTime),
			roleLabels[hit.Role],
			hit.Project,
			hit.SessionID,
			hit.ID,
			hit.Snippet,
		)
		if err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "Showing %d of %d results\n", len(result.Hits), result.Total)

	return err
}
