// Package redact はトークンやパスワードらしい文字列を伏せる。
package redact

import (
	"regexp"
	"strings"
)

const (
	// secretName は秘密情報の名前として扱う語。
	secretName = `(?:password|passwd|passphrase|pwd|secret|token|credentials?|(?:api|access|private|secret)[_-]?key)`

	// secretEnvName は大文字の環境変数名のうち、秘密情報の名前として扱うもの。
	// SECRET_KEY_BASEやAPI_TOKEN_PRODのように、後ろに語が続く名前も含む。
	secretEnvName = `\b(?:(?:[A-Z0-9]+_)*(?:PASSWORD|PASSWD|PASSPHRASE|PASS|PWD|SECRET|TOKEN|CREDENTIALS?)|(?:[A-Z0-9]+_)+KEY)(?:_[A-Z0-9_]+)?` //nolint:gosec // 検出用のパターンで、認証情報ではない

	// secretValue は名前に続く値。引用符で囲まれていれば閉じるまで、なければ空白か引用符までを値とみなす。
	// 日本語の説明文まで伏せないよう、引用符のない値はASCII文字に限る。
	secretValue = `(?:"(?:\\.|[^"\\\n])+"|'(?:\\.|[^'\\\n])+'|\\?["']?[!#-&(-_a-~]+)` //nolint:gosec // 検出用のパターンで、認証情報ではない
)

// tokenFormats は発行元ごとに形式が決まっているトークン。
var tokenFormats = []string{
	`(?:sk|pk|rk)[-_][A-Za-z0-9_-]{16,}`,                        // Anthropic、OpenAI、Stripe
	`(?:gh[pousr]_|github_pat_)[A-Za-z0-9_]{16,}`,               // GitHub
	`glpat-[A-Za-z0-9_-]{16,}`,                                  // GitLab
	`npm_[A-Za-z0-9]{16,}`,                                      // npm
	`xox[a-z]-[A-Za-z0-9-]{10,}`,                                // Slack
	`(?:AKIA|ASIA)[A-Z0-9]{16}`,                                 // AWS
	`AIza[A-Za-z0-9_-]{30,}`,                                    // Google
	`ya29\.[A-Za-z0-9_-]{16,}`,                                  // Google OAuth
	`whsec_[A-Za-z0-9+/=]{16,}`,                                 // Webhookの署名
	`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]*)?`, // JWT
}

// assignment は「名前=値」のパターン。1つ目のグループが値の前まで、2つ目のグループが値になる。
var assignment = regexp.MustCompile(
	`((?:(?i:` + secretName + `)|` + secretEnvName + `)\\?["']?\s*(?::=|=>|[:=])\s*)(` + secretValue + `)`,
)

var (
	// bareCredential はヘッダー名のないBearerとBasicの認証情報。
	bareCredential = regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[A-Za-z0-9._~+/=-]{12,}`)

	// randomLooking はランダムな文字列に現れ、「basic authentication」のような語句には現れない並び。
	randomLooking = regexp.MustCompile(`[0-9]|[a-z][A-Z]`)
)

// plainValues は秘密情報の名前に続いていても伏せない値。コードに定型として現れる。
var plainValues = map[string]bool{
	"include": true, "same-origin": true, "omit": true, // fetchのcredentials
	"true": true, "false": true, "null": true, "undefined": true, "nil": true, "None": true,
	"string": true,
	"***":    true, // 伏せた後の値
}

// rules は秘密情報のパターンと、置き換え後の文字列。上から順に適用する。
var rules = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{
		// 秘密鍵。途中で切れていて終わりの行がない場合は、末尾まで伏せる。
		pattern:     regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\z)`),
		replacement: `***`,
	},
	{
		pattern:     regexp.MustCompile(`\b(?:` + strings.Join(tokenFormats, `|`) + `)`),
		replacement: `***`,
	},
	{
		// Authorizationヘッダー
		pattern:     regexp.MustCompile(`(?i)(authorization\\?["']?\s*[:=]\s*\\?["']?(?:bearer|basic|token)\s+)[A-Za-z0-9._~+/=-]+`),
		replacement: `${1}***`,
	},
	{
		// URLに埋め込まれたパスワード。「@」を含むことがあるため、最後の「@」までを伏せる。
		pattern:     regexp.MustCompile(`(://[^\s/:@\[]*:)[^\s/"<>]+@`),
		replacement: `${1}***@`,
	},
	{
		// 「/」を含むパスワード。「localhost:3000/@vite」のようなポート番号は、数字だけなので伏せない。
		pattern:     regexp.MustCompile(`(://[^\s/:@\[]*:)[0-9]*[^\s0-9/?#@"<>*][^\s"<>]*@`),
		replacement: `${1}***@`,
	},
	{
		// curl -u ユーザー名:パスワード
		pattern:     regexp.MustCompile(`(\s(?:-u|--user)[\s=]+["']?[^\s:"']+:)[^\s"']+`),
		replacement: `${1}***`,
	},
	{
		// --password 値
		pattern:     regexp.MustCompile(`(?i)(--[a-z-]*` + secretName + `\s+)` + secretValue),
		replacement: `${1}***`,
	},
	{
		// パスワードは値
		pattern:     regexp.MustCompile("((?:パスワード|トークン|シークレット|APIキー)\\s*[は:：=]\\s*[「\"'`]?)[!#-&(-_a-~]{4,}"),
		replacement: `${1}***`,
	},
}

// Secrets はsに含まれる秘密情報らしい文字列を***に置き換える。
// 途中で切れた文字列は見落とすため、一部を切り出す前の全文を渡す。
func Secrets(s string) string {
	for _, rule := range rules {
		s = rule.pattern.ReplaceAllString(s, rule.replacement)
	}

	s = bareCredential.ReplaceAllStringFunc(s, redactBareCredential)

	return assignment.ReplaceAllStringFunc(s, redactAssignment)
}

// redactBareCredential は「Bearer 値」の値を伏せる。値がふつうの単語のときは、そのまま返す。
func redactBareCredential(match string) string {
	fields := strings.Fields(match)
	if !randomLooking.MatchString(fields[1]) {
		return match
	}

	return fields[0] + " ***"
}

// redactAssignment は「名前=値」の値を伏せる。値がplainValuesのときは、そのまま返す。
func redactAssignment(match string) string {
	groups := assignment.FindStringSubmatch(match)
	if groups == nil || plainValues[strings.Trim(groups[2], `\"',;)}]`)] {
		return match
	}

	return groups[1] + "***"
}
