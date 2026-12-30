package session_test

import (
	"testing"

	"github.com/Suntory-N-Water/cc-session-search/internal/session"
)

func TestShow_前後の件数を指定したとき_発言を記録された順に秘密情報を伏せて返すこと(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLog(
		t,
		root,
		"s1.jsonl",
		userLine("far-before", "10:00:00", "1"),
		userLine("before", "10:00:01", "2"),
		assistantLine("tool", "10:00:02", `{"type":"tool_use","name":"Bash","input":{"command":"ls"}}`),
		assistantLine("target", "10:00:03", `{"type":"text","text":"password=hunter2"}`),
		userLine("after", "10:00:04", "4"),
		userLine("far-after", "10:00:05", "5"),
	)
	writeLog(t, root, "s2.jsonl", userLine("other-session", "10:00:03", "6"))

	messages, err := session.Show(t.Context(), root, session.ShowOptions{ID: "target", Around: 1})
	if err != nil {
		t.Fatal(err)
	}

	ids := []string{}
	for _, msg := range messages {
		ids = append(ids, msg.ID)
	}
	assertIDs(t, ids, []string{"before", "target", "after"})
	if got := messages[1].Text; got != "password=***" {
		t.Errorf("target text = %q, want %q", got, "password=***")
	}
}
