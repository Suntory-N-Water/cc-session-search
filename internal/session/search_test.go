package session_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/suise-dev/cc-session-search/internal/session"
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

// inSession はレコードにセッションIDを加える。
func inSession(sessionID, line string) string {
	return `{"sessionId":"` + sessionID + `",` + strings.TrimPrefix(line, "{")
}

// search は件数の上限に達しない設定で検索する。
func search(t *testing.T, root string, opts session.SearchOptions) session.SearchResult {
	t.Helper()

	opts.Limit = 100
	opts.PerSession = 100
	result, err := session.Search(t.Context(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// hitIDs は検索に一致した発言のIDを、結果の順に返す。
func hitIDs(result session.SearchResult) []string {
	ids := []string{}
	for _, s := range result.Sessions {
		for _, hit := range s.Hits {
			ids = append(ids, hit.ID)
		}
	}
	return ids
}

// searchIDs は検索に一致した発言のIDを、結果の順に返す。
func searchIDs(t *testing.T, root string, opts session.SearchOptions) []string {
	t.Helper()

	result := search(t, root, opts)
	if len(result.FileErrors) > 0 {
		t.Fatalf("FileErrors = %v, want none", result.FileErrors)
	}
	return hitIDs(result)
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

	result := search(t, root, session.SearchOptions{Terms: []string{"needle"}})

	assertIDs(t, hitIDs(result), []string{"readable"})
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

func TestSearch_発言者を指定したとき_その人の発言だけを返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		userLine("user", "10:00:00", "needle"),
		assistantLine("reply", "10:00:01", `{"type":"text","text":"needle"}`),
		assistantLine("tool", "10:00:02", `{"type":"tool_use","name":"Bash","input":{"command":"needle"}}`),
	)

	got := searchIDs(t, root, session.SearchOptions{
		Terms:        []string{"needle"},
		Speaker:      session.SpeakerUser,
		IncludeTools: true,
	})
	assertIDs(t, got, []string{"user"})

	got = searchIDs(t, root, session.SearchOptions{
		Terms:        []string{"needle"},
		Speaker:      session.SpeakerClaude,
		IncludeTools: true,
	})
	assertIDs(t, got, []string{"tool", "reply"})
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

	result := search(t, root, session.SearchOptions{Terms: []string{"needle"}})

	assertIDs(t, hitIDs(result), []string{"u1"})
	if got := result.Sessions[0].Hits[0].Snippet; got != "needle ***" {
		t.Errorf("Snippet = %q, want %q", got, "needle ***")
	}
}

func TestSearch_一致する発言がないとき_別の探し方で見つかる件数を返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"split.jsonl",
		inSession("split", userLine("split-1", "10:00:00", "テストが通らない")),
		inSession("split", assistantLine("split-2", "10:00:01", `{"type":"text","text":"何回も実行します"}`)),
		inSession("split", assistantLine("split-3", "10:00:02", `{"type":"tool_use","name":"Edit","input":{"new_string":"テストを何回も"}}`)),
	)
	writeLog(t, root, "one-term.jsonl", inSession("one-term", userLine("one-term-1", "10:00:00", "テスト")))

	tests := map[string]struct {
		opts     session.SearchOptions
		expected session.Alternatives
	}{
		"発言者を指定しない":   {session.SearchOptions{}, session.Alternatives{ToolHits: 1, SplitSessions: 1}},
		"利用者の発言だけを探す": {session.SearchOptions{Speaker: session.SpeakerUser}, session.Alternatives{}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tt.opts.Terms = []string{"テスト", "何回も"}

			result := search(t, root, tt.opts)

			assertIDs(t, hitIDs(result), []string{})
			if result.Alternatives != tt.expected {
				t.Errorf("Alternatives = %+v, want %+v", result.Alternatives, tt.expected)
			}
		})
	}
}

func TestSearch_語が秘密情報にだけ含まれるとき_別の探し方の件数にも数えないこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		userLine("secret", "10:00:00", "password=hunter2"),
		userLine("plain", "10:00:01", "テスト"),
		assistantLine("tool", "10:00:02", `{"type":"tool_use","name":"Bash","input":{"command":"login --password=hunter2 # テスト"}}`),
	)

	result := search(t, root, session.SearchOptions{Terms: []string{"hunter2", "テスト"}})

	if result.Alternatives != (session.Alternatives{}) {
		t.Errorf("Alternatives = %+v, want zero", result.Alternatives)
	}
}

func TestSearch_過去に同じ語を検索していたとき_その検索の実行を返さないこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		assistantLine("search", "10:00:00", `{"type":"tool_use","name":"Bash","input":{"command":"cc-session-search search needle","description":"過去の会話を検索"}}`),
		assistantLine("search-by-path", "10:00:01", `{"type":"tool_use","name":"Bash","input":{"command":"~/go/bin/cc-session-search search needle"}}`),
		assistantLine("skill", "10:00:02", `{"type":"tool_use","name":"Skill","input":{"skill":"cc-session-search","args":"needle"}}`),
		assistantLine("with-work", "10:00:03", `{"type":"tool_use","name":"Bash","input":{"command":"cc-session-search search a && git commit -m needle"}}`),
		assistantLine("edit", "10:00:04", `{"type":"tool_use","name":"Edit","input":{"new_string":"needle"}}`),
		assistantLine("search-with-pipe", "10:00:05", `{"type":"tool_use","name":"Bash","input":{"command":"cc-session-search search needle 2>&1 | head"}}`),
		assistantLine("with-work-lines", "10:00:06", `{"type":"tool_use","name":"Bash","input":{"command":"cc-session-search search a\ngit commit -m needle","description":"b"}}`),
		assistantLine("with-work-or", "10:00:07", `{"type":"tool_use","name":"Bash","input":{"command":"cc-session-search search a || git commit -m needle"}}`),
	)

	got := searchIDs(t, root, session.SearchOptions{Terms: []string{"needle"}, IncludeTools: true})

	assertIDs(t, got, []string{"with-work-or", "with-work-lines", "edit", "with-work"})
}

func TestSearch_利用者が発言を編集して送り直したとき_一致した中で最後に送った発言だけを返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// 送り直した発言は、編集前の発言と同じ親を持つ。
	withParent := func(parent, line string) string {
		return `{"parentUuid":"` + parent + `",` + strings.TrimPrefix(line, "{")
	}
	writeLog(
		t,
		root,
		"s1.jsonl",
		withParent("reply-1", userLine("first", "10:00:00", "needle")),
		withParent("reply-1", userLine("edited", "10:00:01", "needle 追記")),
		withParent("reply-1", userLine("rewritten", "10:00:02", "別の依頼")),
		withParent("reply-2", userLine("next", "10:00:03", "needle")),
	)

	result := search(t, root, session.SearchOptions{Terms: []string{"needle"}})

	assertIDs(t, hitIDs(result), []string{"next", "edited"})
	if result.TotalHits != 2 {
		t.Errorf("TotalHits = %d, want 2", result.TotalHits)
	}
}

func TestSearch_複数の会話に一致したとき_会話ごとに上限の件数までまとめて返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"busy.jsonl",
		inSession("busy", userLine("busy-1", "10:00:00", "needle")),
		inSession("busy", userLine("busy-2", "10:00:02", "needle")),
		inSession("busy", userLine("busy-3", "10:00:04", "needle")),
	)
	writeLog(t, root, "quiet.jsonl", inSession("quiet", userLine("quiet-1", "10:00:03", "needle")))
	writeLog(t, root, "oldest.jsonl", inSession("oldest", userLine("oldest-1", "09:00:00", "needle")))

	result, err := session.Search(t.Context(), root, session.SearchOptions{
		Terms:      []string{"needle"},
		Limit:      2,
		PerSession: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	assertIDs(t, hitIDs(result), []string{"busy-3", "busy-2", "quiet-1"})
	if result.TotalSessions != 3 || result.TotalHits != 5 {
		t.Errorf("TotalSessions, TotalHits = %d, %d, want 3, 5", result.TotalSessions, result.TotalHits)
	}
	if got := result.Sessions[0].Total; got != 3 {
		t.Errorf("Sessions[0].Total = %d, want 3", got)
	}
}
