// Command cc-session-search はClaude Codeの過去の会話を検索する。
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Suntory-N-Water/cc-session-search/internal/cli"
)

func main() {
	// os.Exitはdeferを実行しないため、処理はrunに分ける。
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}
