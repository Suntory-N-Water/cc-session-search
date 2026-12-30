package redact_test

import (
	"testing"

	"github.com/Suntory-N-Water/cc-session-search/internal/redact"
)

func TestSecrets(t *testing.T) {
	t.Parallel()

	// 値はすべて架空のもの。
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"発行元の形式に一致するトークンのとき、トークンだけを伏せること", "key is sk-ant-api03-AAAAAAAAAAAAAAAA end", "key is *** end"},
		{"環境変数への代入のとき、値を伏せること", "export DB_PASSWORD=hunter2 && run", "export DB_PASSWORD=*** && run"},
		{"JSONの項目のとき、空白を含む値を最後まで伏せること", `{"password": "abc def", "id": 1}`, `{"password": ***, "id": 1}`},
		{"コマンドのオプションのとき、値を伏せること", "login --token abc123 --verbose", "login --token *** --verbose"},
		{"Authorizationヘッダーのとき、認証情報を伏せること", "Authorization: Bearer abcdefghijkl1234", "Authorization: Bearer ***"},
		{"URLにパスワードがあるとき、パスワードを伏せること", "postgres://bob:pw123@localhost/db", "postgres://bob:***@localhost/db"},
		{"日本語でパスワードを書いたとき、値だけを伏せること", "パスワードは hunter2 です", "パスワードは *** です"},
		{"秘密鍵の終わりの行がないとき、末尾まで伏せること", "a\n-----BEGIN PRIVATE KEY-----\nMIIE\nabcd", "a\n***"},
		{"秘密情報を含まないとき、元の文のまま返すこと", "max_tokens: 4096のトークン数を調べる", "max_tokens: 4096のトークン数を調べる"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := redact.Secrets(tt.input)

			if got != tt.expected {
				t.Errorf("Secrets(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}
