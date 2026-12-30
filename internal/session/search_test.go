package session_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Suntory-N-Water/cc-session-search/internal/session"
)

// writeLog はroot以下に、linesを1行ずつ書いたログを作る。
func writeLog(t *testing.T, root, name string, lines ...string) {
	t.Helper()

	path := filepath.Join(root, "-tmp-demo", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// userLine は利用者が入力した発言のレコードを作る。clockは「10:00:00」の形式で渡す。
func userLine(id, clock, text string) string {
	return `{"type":"user","uuid":"` + id + `","timestamp":"2026-12-01T` + clock + `Z","promptSource":"typed","origin":{"kind":"human"},"message":{"content":"` + text + `"}}`
}

// assistantLine は1つのブロックを持つClaudeのレコードを作る。
func assistantLine(id, clock, block string) string {
	return `{"type":"assistant","uuid":"` + id + `","timestamp":"2026-12-01T` + clock + `Z","message":{"content":[` + block + `]}}`
}

// searchIDs は検索に一致した発言のIDを、結果の順に返す。
func searchIDs(t *testing.T, root string, opts session.SearchOptions) []string {
	t.Helper()

	opts.Limit = 100
	result, err := session.Search(t.Context(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.FileErrors) > 0 {
		t.Fatalf("FileErrors = %v, want none", result.FileErrors)
	}

	ids := []string{}
	for _, hit := range result.Hits {
		ids = append(ids, hit.ID)
	}
	return ids
}

func assertIDs(t *testing.T, got, expected []string) {
	t.Helper()

	if !slices.Equal(got, expected) {
		t.Errorf("ids = %q, want %q", got, expected)
	}
}

func TestSearch_自動送信の文やツール出力があるとき_利用者とClaudeの発言だけを返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		userLine("typed", "10:00:00", "needle"),
		`{"type":"user","uuid":"command","timestamp":"2026-12-01T10:00:01Z","origin":{"kind":"human"},"message":{"content":"<command-name>/fix</command-name>\n<command-args>needle</command-args>"}}`,
		assistantLine("reply", "10:00:02", `{"type":"text","text":"needle"}`),
		`{"type":"user","uuid":"sdk","promptSource":"sdk","origin":{"kind":"human"},"message":{"content":"needle"}}`,
		`{"type":"user","uuid":"notification","promptSource":"system","origin":{"kind":"task-notification"},"message":{"content":"needle"}}`,
		`{"type":"user","uuid":"skill","isMeta":true,"message":{"content":"needle"}}`,
		`{"type":"user","uuid":"summary","isCompactSummary":true,"message":{"content":"needle"}}`,
		`{"type":"user","uuid":"result","message":{"content":[{"type":"tool_result","content":"needle"}]}}`,
		assistantLine("thinking", "10:00:03", `{"type":"thinking","thinking":"needle"}`),
		assistantLine("tool", "10:00:04", `{"type":"tool_use","name":"Bash","input":{"command":"needle"}}`),
	)
	writeLog(
		t,
		root,
		"s1/subagents/agent-1.jsonl",
		`{"type":"user","uuid":"reminder","isSidechain":true,"isMeta":true,"message":{"content":"needle"}}`,
		assistantLine("agent", "10:00:05", `{"type":"text","text":"needle"}`),
	)

	got := searchIDs(t, root, session.SearchOptions{Terms: []string{"needle"}})
	assertIDs(t, got, []string{"reply", "command", "typed"})

	// ツールの入力とサブエージェントの会話は、指定したときだけ加わる。
	got = searchIDs(t, root, session.SearchOptions{
		Terms:            []string{"needle"},
		IncludeTools:     true,
		IncludeSubagents: true,
	})
	assertIDs(t, got, []string{"agent", "tool", "reply", "command", "typed"})
}

func TestSearch_Claudeの作業中に利用者が発言したとき_その発言を返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		`{"type":"attachment","uuid":"queued","timestamp":"2026-12-01T10:00:00Z","attachment":{"type":"queued_command","prompt":"needle","origin":{"kind":"human"}}}`,
		`{"type":"attachment","uuid":"notification","timestamp":"2026-12-01T10:00:01Z","attachment":{"type":"queued_command","prompt":"needle","origin":{"kind":"task-notification"}}}`,
	)

	got := searchIDs(t, root, session.SearchOptions{Terms: []string{"needle"}})

	assertIDs(t, got, []string{"queued"})
}

func TestSearch_読めないディレクトリがあるとき_残りのログの発言とエラーを返すこと(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("rootは権限のないディレクトリも読めるため、条件を作れない")
	}
	root := t.TempDir()
	writeLog(t, root, "s1.jsonl", userLine("readable", "10:00:00", "needle"))
	if err := os.Mkdir(filepath.Join(root, "locked"), 0o000); err != nil {
		t.Fatal(err)
	}

	result, err := session.Search(t.Context(), root, session.SearchOptions{Terms: []string{"needle"}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Hits) != 1 || result.Hits[0].ID != "readable" {
		t.Errorf("Hits = %+v, want only %q", result.Hits, "readable")
	}
	if len(result.FileErrors) != 1 {
		t.Errorf("FileErrors = %v, want one error", result.FileErrors)
	}
}

func TestSearch_壊れた行と長い行があるとき_残りの行からも発言を返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		`{"type":"assistant","uuid":"broken","message":{"content":[{"type":"te`,
		// 初期バッファの1MBを超える行
		userLine("long", "10:00:00", strings.Repeat("a", 2<<20)+" needle"),
		userLine("last", "10:00:01", "needle"),
	)

	got := searchIDs(t, root, session.SearchOptions{Terms: []string{"needle"}})

	assertIDs(t, got, []string{"last", "long"})
}

func TestSearch_複数の語を指定したとき_すべてを含む発言を新しい順に返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		userLine("old", "10:00:00", "Hydrationのエラー"),
		userLine("one-term", "10:00:01", "hydrationの説明"),
		userLine("new", "10:00:03", "エラーはhydrationが原因"),
	)
	writeLog(t, root, "s2.jsonl", userLine("middle", "10:00:02", "HYDRATION エラー"))

	got := searchIDs(t, root, session.SearchOptions{Terms: []string{"hydration", "エラー"}})

	assertIDs(t, got, []string{"new", "middle", "old"})
}

func TestSearch_実行中のセッションを指定したとき_その会話とサブエージェントの会話を返さないこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(t, root, "current.jsonl", userLine("current", "10:00:00", "needle"))
	writeLog(t, root, "current/subagents/agent-1.jsonl", assistantLine("current-agent", "10:00:01", `{"type":"text","text":"needle"}`))
	writeLog(t, root, "past.jsonl", userLine("past", "10:00:02", "needle"))

	got := searchIDs(t, root, session.SearchOptions{
		Terms:            []string{"needle"},
		IncludeSubagents: true,
		ExcludeSessionID: "current",
	})

	assertIDs(t, got, []string{"past"})
}

func TestSearch_一致箇所の切り出しがトークンの途中になるとき_トークンを伏せること(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	token := "sk-ant-api03-" + strings.Repeat("A", 200)
	writeLog(t, root, "s1.jsonl", userLine("u1", "10:00:00", "needle "+token))

	result, err := session.Search(t.Context(), root, session.SearchOptions{Terms: []string{"needle"}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Hits) != 1 || result.Hits[0].Snippet != "needle ***" {
		t.Errorf("Hits = %+v, want one hit with snippet %q", result.Hits, "needle ***")
	}
}
