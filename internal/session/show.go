package session

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/Suntory-N-Water/cc-session-search/internal/redact"
)

// ErrNotFound は指定したIDの発言がログにないことを表す。
var ErrNotFound = errors.New("message not found")

// ShowOptions は表示の条件を表す。
type ShowOptions struct {
	ID           string
	Around       int  // 指定した発言の前後に、それぞれ何件表示するか
	IncludeTools bool // 前後のやり取りにツールの入力を含める
}

// Show は指定した発言と、その前後の発言を古い順に返す。
func Show(ctx context.Context, root string, opts ShowOptions) ([]Message, error) {
	paths, skipped, err := listFiles(root, true, "")
	if err != nil {
		return nil, err
	}

	path, err := findFile(ctx, paths, opts.ID)
	if errors.Is(err, ErrNotFound) {
		// 読めなかったディレクトリに発言がある可能性もあるため、エラーを一緒に返す。
		return nil, errors.Join(append([]error{err}, skipped...)...)
	}
	if err != nil {
		return nil, err
	}

	messages := []Message{}
	err = readLines(path, func(line []byte) {
		msg, ok := parseMessage(line)
		if !ok {
			return
		}
		// 指定した発言がツールの入力のときは、IncludeToolsがfalseでも表示する。
		if msg.Role != RoleTool || opts.IncludeTools || msg.ID == opts.ID {
			messages = append(messages, msg)
		}
	})
	if err != nil {
		return nil, err
	}

	target := slices.IndexFunc(messages, func(msg Message) bool { return msg.ID == opts.ID })
	if target < 0 {
		return nil, ErrNotFound
	}

	start := max(0, target-opts.Around)
	end := min(len(messages), target+opts.Around+1)
	shown := messages[start:end]
	for i := range shown {
		shown[i].Text = redact.Secrets(shown[i].Text)
	}

	return shown, nil
}

// findFile は指定したIDの発言を含むファイルを探す。
func findFile(ctx context.Context, paths []string, id string) (string, error) {
	// 見つかったらcancelを呼び、残りのファイルを読まずに終える。
	searchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex // foundとfileErrsを保護する
		found    string
		fileErrs []error
	)
	forEachFile(searchCtx, paths, func(_ int, path string) {
		hasMessage := false
		err := readLines(path, func(line []byte) {
			// 全行をJSONとして読むと遅いため、IDを含む行だけを読む。
			if hasMessage || !bytes.Contains(line, []byte(id)) {
				return
			}
			msg, ok := parseMessage(line)
			hasMessage = ok && msg.ID == id
		})

		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			fileErrs = append(fileErrs, err)
		}
		if hasMessage {
			found = path
			cancel()
		}
	})

	if err := ctx.Err(); err != nil {
		return "", err
	}
	if found == "" {
		// 読めなかったファイルに発言がある可能性もあるため、エラーを一緒に返す。
		return "", errors.Join(append([]error{ErrNotFound}, fileErrs...)...)
	}

	return found, nil
}
