// Package session はClaude Codeのセッションログを読み、会話の検索と表示を行う。
package session

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Role は発言の種類を表す。
type Role string

// 発言の種類。
const (
	RoleUser        Role = "user"         // 利用者が入力した発言
	RoleAssistant   Role = "assistant"    // Claudeの返答本文
	RoleTool        Role = "tool"         // ツールの入力
	RoleAgentPrompt Role = "agent_prompt" // サブエージェントへの依頼文
)

// Message はログの1レコードから取り出した発言を表す。
type Message struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	Project   string    `json:"project"` // 発言した時点の作業ディレクトリ
	Time      time.Time `json:"time"`
	Role      Role      `json:"role"`
	Text      string    `json:"text"`

	parentID string // 直前のレコードのID。利用者が入力欄から送った発言にだけ設定する
}

// record はJSONLの1行のうち、発言を取り出すのに使う項目を表す。
type record struct {
	Type              string    `json:"type"`
	UUID              string    `json:"uuid"`
	ParentUUID        string    `json:"parentUuid"`
	SessionID         string    `json:"sessionId"`
	CWD               string    `json:"cwd"`
	Timestamp         time.Time `json:"timestamp"`
	IsMeta            bool      `json:"isMeta"`
	IsSidechain       bool      `json:"isSidechain"`
	IsAPIErrorMessage bool      `json:"isApiErrorMessage"`
	PromptSource      string    `json:"promptSource"`
	Origin            struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// Claudeの作業中に利用者が送った発言は、userレコードではなくattachmentに記録される。
	Attachment struct {
		Type   string          `json:"type"`
		Prompt json.RawMessage `json:"prompt"`
		Origin struct {
			Kind string `json:"kind"`
		} `json:"origin"`
	} `json:"attachment"`
}

// block はmessage.contentが配列のときの1要素を表す。
type block struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// parseMessage はログの1行から発言を取り出す。
// 壊れた行と、発言ではないレコードではfalseを返す。
func parseMessage(line []byte) (Message, bool) {
	var rec record
	if err := json.Unmarshal(line, &rec); err != nil {
		return Message{}, false
	}

	role, ok := rec.role()
	if !ok {
		return Message{}, false
	}

	content := rec.Message.Content
	if rec.Type == "attachment" {
		content = rec.Attachment.Prompt
	}
	text, toolInput := parseContent(content)
	if role == RoleUser {
		text = expandSlashCommand(text)
	}
	// Claude Codeは、返答本文とツールの呼び出しを別のレコードに記録する。
	if role == RoleAssistant && text == "" {
		role = RoleTool
		text = toolInput
	}
	if strings.TrimSpace(text) == "" {
		return Message{}, false
	}

	msg := Message{
		ID:        rec.UUID,
		SessionID: rec.SessionID,
		Project:   rec.CWD,
		Time:      rec.Timestamp,
		Role:      role,
		Text:      text,
	}
	if rec.Type == "user" && role == RoleUser {
		msg.parentID = rec.ParentUUID
	}

	return msg, true
}

// role は発言の種類を返す。自動で送られた文など、発言として扱わないレコードではfalseを返す。
func (r *record) role() (Role, bool) {
	if r.IsMeta || r.IsAPIErrorMessage {
		return "", false
	}

	switch r.Type {
	case "assistant":
		return RoleAssistant, true
	case "user":
		if r.Origin.Kind == "human" && r.PromptSource != "sdk" {
			return RoleUser, true
		}
		// サブエージェントのログでは、先頭のuserレコードが依頼文になる。
		if r.IsSidechain && r.ParentUUID == "" {
			return RoleAgentPrompt, true
		}
	case "attachment":
		if r.Attachment.Type == "queued_command" && r.Attachment.Origin.Kind == "human" {
			return RoleUser, true
		}
	}

	return "", false
}

// parseContent はmessage.contentから、本文とツールの入力を取り出す。
func parseContent(content json.RawMessage) (text, toolInput string) {
	// contentは文字列の場合と、ブロックの配列の場合がある。
	if bytes.HasPrefix(content, []byte(`"`)) {
		if err := json.Unmarshal(content, &text); err != nil {
			return "", ""
		}
		return text, ""
	}

	var blocks []block
	if err := json.Unmarshal(content, &blocks); err != nil {
		return "", ""
	}

	texts := []string{}
	toolInputs := []string{}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "tool_use":
			toolInputs = append(toolInputs, formatToolInput(b.Name, b.Input))
		}
	}

	return strings.Join(texts, "\n"), strings.Join(toolInputs, "\n")
}

// formatToolInput はツールの入力を、1項目ずつ「項目名: 値」の形式にする。
// JSONのままだと改行や引用符がエスケープされ、入力したとおりの語で検索できない。
func formatToolInput(name string, input json.RawMessage) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(input, &fields); err != nil {
		return name + "\n" + string(input)
	}

	var b strings.Builder
	b.WriteString(name)
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		// 文字列はエスケープを戻し、それ以外の値はJSONのまま出力する。
		value := string(fields[key])
		var s string
		if err := json.Unmarshal(fields[key], &s); err == nil {
			value = s
		}
		b.WriteString("\n" + key + ": " + value)
	}

	return b.String()
}

var (
	commandNamePattern = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	commandArgsPattern = regexp.MustCompile(`(?s)<command-args>(.*)</command-args>`)
)

// expandSlashCommand はスラッシュコマンドの記録を「/コマンド名 引数」に直す。
// スラッシュコマンドではない発言は、そのまま返す。
func expandSlashCommand(text string) string {
	if !strings.HasPrefix(text, "<command-") {
		return text
	}

	name := commandNamePattern.FindStringSubmatch(text)
	if name == nil {
		return text
	}
	args := commandArgsPattern.FindStringSubmatch(text)
	if args == nil {
		return name[1]
	}

	return strings.TrimSpace(name[1] + " " + args[1])
}
