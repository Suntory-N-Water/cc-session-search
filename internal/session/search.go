package session

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/suise-dev/cc-session-search/internal/redact"
)

// snippetRadius は一致箇所の前後に表示する文字数。
const snippetRadius = 60

// ownSearchPattern はこのCLIで検索しただけのツールの入力に一致する。
// 検索した語を必ず含むため、除かないと、過去の作業ではなく過去の検索が見つかる。
// 「;」「&&」「||」や改行でほかのコマンドも実行しているときは、作業の記録として残す。
// 出力を絞り込むだけの「2>&1」と「|」は、検索の一部とみなす。
// commandの値が終わったことは、次の項目の「項目名: 」か末尾で判断する。
var ownSearchPattern = regexp.MustCompile(
	`^(?:Bash\ncommand: (?:time )?(?:\S*/)?cc-session-search search\b(?:[^;&|\n]|>&\d|\|[^;&|\n])*(?:\n\w+: |$)` +
		`|Skill\n(?s:.*\n)?skill: (?:\S+:)?cc-session-search$)`,
)

// Speaker は発言した人を表す。
type Speaker string

// 検索対象にする発言者。
const (
	SpeakerAny    Speaker = ""
	SpeakerUser   Speaker = "user"   // 利用者が入力した発言だけ
	SpeakerClaude Speaker = "claude" // 利用者の発言以外。ツールの入力とサブエージェントへの依頼文も含む
)

// SearchOptions は検索の条件を表す。
type SearchOptions struct {
	Terms            []string // すべてを含む発言を探す。大文字と小文字は区別しない
	Project          string   // 空なら全プロジェクトを検索する
	Speaker          Speaker
	Limit            int // 返す会話の数
	PerSession       int // 1つの会話につき返す発言の数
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

	parentID string
}

// Group は1つの会話の中で、検索に一致した発言を表す。
type Group struct {
	SessionID string `json:"session_id"`
	Total     int    `json:"total"` // PerSessionで絞る前の件数
	Hits      []Hit  `json:"hits"`  // 新しい順に、最大PerSession件
}

// SearchResult は検索の結果を表す。
type SearchResult struct {
	Sessions      []Group      // 一致した発言が新しい順に、最大Limit件
	TotalSessions int          // Limitで絞る前の会話の数
	TotalHits     int          // LimitとPerSessionで絞る前の発言の数
	Alternatives  Alternatives // 0件のときだけ設定する
	FileErrors    []error      // 読めなかったファイルとディレクトリのエラー。ほかのファイルの検索は続ける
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

	hits = dropResent(hits)
	sessions := groupBySession(hits, opts.PerSession)

	var alternatives Alternatives
	if len(hits) == 0 {
		alternatives = findAlternatives(ctx, paths, opts, terms)
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
	}

	return SearchResult{
		Sessions:      sessions[:min(opts.Limit, len(sessions))],
		TotalSessions: len(sessions),
		TotalHits:     len(hits),
		Alternatives:  alternatives,
		FileErrors:    append(skipped, slices.DeleteFunc(errsByFile, func(err error) bool { return err == nil })...),
	}, nil
}

// dropResent は新しい順に並んだ発言から、利用者が後で編集して送り直した発言を除く。
// 送り直した発言は、編集前の発言と同じ親を持つ。
// 送り直した発言が検索に一致しなかったときは、編集前の発言を残す。
func dropResent(hits []Hit) []Hit {
	type position struct{ sessionID, parentID string }
	seen := map[position]bool{}

	return slices.DeleteFunc(hits, func(hit Hit) bool {
		if hit.parentID == "" {
			return false
		}
		pos := position{hit.SessionID, hit.parentID}
		isResent := seen[pos]
		seen[pos] = true
		return isResent
	})
}

// groupBySession は新しい順に並んだ発言を会話ごとにまとめ、会話ごとに新しいperSession件だけを残す。
func groupBySession(hits []Hit, perSession int) []Group {
	sessions := []Group{}
	indexes := map[string]int{}
	for _, hit := range hits {
		i, ok := indexes[hit.SessionID]
		if !ok {
			i = len(sessions)
			indexes[hit.SessionID] = i
			sessions = append(sessions, Group{SessionID: hit.SessionID})
		}

		sessions[i].Total++
		if len(sessions[i].Hits) < perSession {
			sessions[i].Hits = append(sessions[i].Hits, hit)
		}
	}

	return sessions
}

// accepts は発言が検索対象に含まれるかを返す。
func (o SearchOptions) accepts(msg Message) bool {
	if msg.Role == RoleTool && !o.IncludeTools {
		return false
	}
	if msg.Role == RoleTool && ownSearchPattern.MatchString(msg.Text) {
		return false
	}
	if o.Speaker != SpeakerAny && (o.Speaker == SpeakerUser) != (msg.Role == RoleUser) {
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
		parentID:  msg.parentID,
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
