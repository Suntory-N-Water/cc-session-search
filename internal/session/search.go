package session

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Suntory-N-Water/cc-session-search/internal/redact"
)

// snippetRadius は一致箇所の前後に表示する文字数。
const snippetRadius = 60

// SearchOptions は検索の条件を表す。
type SearchOptions struct {
	Terms            []string // すべてを含む発言を探す。大文字と小文字は区別しない
	Project          string   // 空なら全プロジェクトを検索する
	Limit            int
	IncludeTools     bool
	IncludeSubagents bool
	ExcludeSessionID string // 検索を実行している会話のセッションID
}

// Hit は検索に一致した発言を表す。
type Hit struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	Project   string    `json:"project"`
	Time      time.Time `json:"time"`
	Role      Role      `json:"role"`
	Snippet   string    `json:"snippet"`
}

// SearchResult は検索の結果を表す。
type SearchResult struct {
	Hits       []Hit   // 新しい順に、最大Limit件
	Total      int     // Limitで絞る前の件数
	FileErrors []error // 読めなかったファイルとディレクトリのエラー。ほかのファイルの検索は続ける
}

// Search はroot以下のログから、条件に合う発言を新しい順に返す。
func Search(ctx context.Context, root string, opts SearchOptions) (SearchResult, error) {
	paths, skipped, err := listFiles(root, opts.IncludeSubagents, opts.ExcludeSessionID)
	if err != nil {
		return SearchResult{}, err
	}

	terms := make([]string, 0, len(opts.Terms))
	for _, term := range opts.Terms {
		terms = append(terms, strings.ToLower(term))
	}

	// goroutineごとに別の要素へ書き込むため、排他制御は要らない。
	hitsByFile := make([][]Hit, len(paths))
	errsByFile := make([]error, len(paths))
	forEachFile(ctx, paths, func(i int, path string) {
		errsByFile[i] = readLines(path, func(line []byte) {
			msg, ok := parseMessage(line)
			if !ok || !opts.accepts(msg) {
				return
			}
			if hit, ok := match(msg, terms); ok {
				hitsByFile[i] = append(hitsByFile[i], hit)
			}
		})
	})
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}

	hits := slices.Concat(hitsByFile...)
	slices.SortFunc(hits, func(a, b Hit) int {
		return cmp.Or(b.Time.Compare(a.Time), cmp.Compare(a.ID, b.ID))
	})

	return SearchResult{
		Hits:       hits[:min(opts.Limit, len(hits))],
		Total:      len(hits),
		FileErrors: append(skipped, slices.DeleteFunc(errsByFile, func(err error) bool { return err == nil })...),
	}, nil
}

// accepts は発言が検索対象に含まれるかを返す。
func (o SearchOptions) accepts(msg Message) bool {
	if msg.Role == RoleTool && !o.IncludeTools {
		return false
	}

	return o.Project == "" || inProject(msg.Project, o.Project)
}

// inProject は作業ディレクトリがprojectか、その下にあるかを返す。
// projectには、ディレクトリ名と絶対パスのどちらも指定できる。
func inProject(cwd, project string) bool {
	return strings.Contains(cwd+"/", "/"+strings.Trim(project, "/")+"/")
}

// match は発言がtermsをすべて含むかを調べ、含むときは一致箇所を切り出す。
// termsは小文字にして渡す。
func match(msg Message, terms []string) (Hit, bool) {
	if !containsAll(strings.ToLower(msg.Text), terms) {
		return Hit{}, false
	}

	// 切り出してから伏せると、途中で切れたトークンを見落とすため、先に全文を伏せる。
	// 伏せる処理は遅いので、一致した発言だけに行う。
	// 伏せた部分にだけ一致していた発言は、結果に含めない。
	text := redact.Secrets(msg.Text)
	lower := strings.ToLower(text)
	if !containsAll(lower, terms) {
		return Hit{}, false
	}

	return Hit{
		ID:        msg.ID,
		SessionID: msg.SessionID,
		Project:   msg.Project,
		Time:      msg.Time,
		Role:      msg.Role,
		Snippet:   snippet(text, lower, terms),
	}, true
}

func containsAll(s string, terms []string) bool {
	for _, term := range terms {
		if !strings.Contains(s, term) {
			return false
		}
	}

	return true
}

// snippet は語ごとに最初の一致箇所の前後を切り出し、1行にまとめる。
// lowerはtextを小文字にしたもの。
func snippet(text, lower string, terms []string) string {
	// 小文字にするとバイト数が変わる文字があるため、位置は文字数で数える。
	runes := []rune(text)

	excerpts := []string{}
	for _, term := range terms {
		isShown := slices.ContainsFunc(excerpts, func(excerpt string) bool {
			return strings.Contains(strings.ToLower(excerpt), term)
		})
		if isShown {
			continue
		}

		before, _, _ := strings.Cut(lower, term)
		matchStart := utf8.RuneCountInString(before)
		matchEnd := matchStart + utf8.RuneCountInString(term)
		start := max(0, matchStart-snippetRadius)
		end := min(len(runes), matchEnd+snippetRadius)

		excerpt := string(runes[start:end])
		if start > 0 {
			excerpt = "…" + excerpt
		}
		if end < len(runes) {
			excerpt += "…"
		}
		excerpts = append(excerpts, excerpt)
	}

	// 改行や連続する空白を、1つの空白にまとめる。
	return strings.Join(strings.Fields(strings.Join(excerpts, " ")), " ")
}
