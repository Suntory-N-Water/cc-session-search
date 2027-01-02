package session

import (
	"context"
	"slices"
	"strings"

	"github.com/suise-dev/cc-session-search/internal/redact"
)

// Alternatives は検索が0件のときに、別の探し方をすれば見つかる件数を表す。
type Alternatives struct {
	ToolHits      int `json:"tool_hits"`      // ツールの入力も検索したときに一致する件数
	SplitSessions int `json:"split_sessions"` // すべての語を、別々の発言に分けて含む会話の数
}

// termsFound は会話のIDごとに、各語が見つかったかを表す。
type termsFound map[string][]bool

// findAlternatives はoptsの検索が0件だったときに、別の探し方で見つかる件数を数える。
// termsは小文字にして渡す。
// 読めなかったファイルのエラーは、先に行った検索で報告済みのため無視する。
func findAlternatives(ctx context.Context, paths []string, opts SearchOptions, terms []string) Alternatives {
	withTools := opts
	withTools.IncludeTools = true

	// goroutineごとに別の要素へ書き込むため、排他制御は要らない。
	toolHitsByFile := make([]int, len(paths))
	foundByFile := make([]termsFound, len(paths))
	forEachFile(ctx, paths, func(i int, path string) {
		found := termsFound{}
		_ = readLines(path, func(line []byte) {
			msg, ok := parseMessage(line)
			if !ok || !withTools.accepts(msg) {
				return
			}
			if opts.accepts(msg) {
				found.add(msg, terms)
				return
			}
			if _, ok := match(msg, terms); ok {
				toolHitsByFile[i]++
			}
		})
		foundByFile[i] = found
	})

	var result Alternatives
	for _, n := range toolHitsByFile {
		result.ToolHits += n
	}
	for _, found := range mergeFound(foundByFile) {
		if !slices.Contains(found, false) {
			result.SplitSessions++
		}
	}

	return result
}

// add は発言に含まれる語を記録する。
func (f termsFound) add(msg Message, terms []string) {
	found := f[msg.SessionID]
	if found == nil {
		found = make([]bool, len(terms))
		f[msg.SessionID] = found
	}

	hasNewTerm := func(text string) bool {
		for i, term := range terms {
			if !found[i] && strings.Contains(text, term) {
				return true
			}
		}
		return false
	}
	// 伏せる処理は遅いので、まだ見つかっていない語を含む発言だけに行う。
	if !hasNewTerm(strings.ToLower(msg.Text)) {
		return
	}

	lower := strings.ToLower(redact.Secrets(msg.Text))
	for i, term := range terms {
		found[i] = found[i] || strings.Contains(lower, term)
	}
}

// mergeFound はファイルごとの記録を会話ごとにまとめる。
// 1つの会話のログは、本体とサブエージェントで別のファイルに分かれている。
func mergeFound(foundByFile []termsFound) termsFound {
	merged := termsFound{}
	for _, byID := range foundByFile {
		for id, found := range byID {
			if merged[id] == nil {
				merged[id] = found
				continue
			}
			for i, ok := range found {
				merged[id][i] = merged[id][i] || ok
			}
		}
	}

	return merged
}
