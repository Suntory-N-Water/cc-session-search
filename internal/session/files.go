package session

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

const (
	initialLineSize = 1 << 20 // 1MB
	maxLineSize     = 1 << 30 // 1GB。bufio.Scannerの既定の64KBでは、長い行で読み取りが止まる
)

// listFiles はroot以下にあるJSONLのパスを返す。
// excludeSessionIDが空でなければ、そのセッションのログを除く。
// root以下に読めないディレクトリがあれば、そこだけを飛ばし、そのエラーをskippedで返す。
func listFiles(root string, includeSubagents bool, excludeSessionID string) (paths []string, skipped []error, err error) {
	// WalkDirはrootがシンボリックリンクのときにリンク先をたどらないため、先に実体のパスにする。
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, fmt.Errorf("listing session logs: %w", err)
	}

	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			// root以外でエラーが渡されるのは、ディレクトリの中身を読めなかったときだけ。
			skipped = append(skipped, err)
			return filepath.SkipDir
		}

		// 本体の会話は<セッションID>.jsonl、サブエージェントの会話は<セッションID>/subagents/にある。
		if entry.IsDir() {
			isExcludedSession := excludeSessionID != "" && entry.Name() == excludeSessionID
			isExcludedSubagents := !includeSubagents && entry.Name() == "subagents"
			if isExcludedSession || isExcludedSubagents {
				return filepath.SkipDir
			}
			return nil
		}

		isExcludedSession := excludeSessionID != "" && entry.Name() == excludeSessionID+".jsonl"
		if filepath.Ext(path) == ".jsonl" && !isExcludedSession {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("listing session logs: %w", err)
	}

	return paths, skipped, nil
}

// readLines はファイルを1行ずつ読み、visitに渡す。
// lineの中身は次の行を読むと上書きされるため、visitの外で使うときはコピーする。
func readLines(path string, visit func(line []byte)) error {
	file, err := os.Open(path) //nolint:gosec // pathはlistFilesが見つけたログに限られる
	if err != nil {
		return fmt.Errorf("opening session log: %w", err)
	}
	defer file.Close() //nolint:errcheck // 読み取り専用なので、閉じるのに失敗しても結果に影響しない

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, initialLineSize), maxLineSize)
	for scanner.Scan() {
		visit(scanner.Bytes())
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}

	return nil
}

// forEachFile はCPUの数だけgoroutineを起動し、pathsの各ファイルをvisitに渡す。
// visitは複数のgoroutineから同時に呼ばれる。ctxがキャンセルされたら、残りのファイルを渡さずに終える。
func forEachFile(ctx context.Context, paths []string, visit func(index int, path string)) {
	indexes := make(chan int)

	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range indexes {
				visit(i, paths[i])
			}
		})
	}

	// deferは後に書いたものから実行される。channelを閉じて各goroutineのrangeを終わらせ、全員の終了を待つ。
	defer wg.Wait()
	defer close(indexes)

	for i := range paths {
		select {
		case indexes <- i:
		case <-ctx.Done():
			return
		}
	}
}
