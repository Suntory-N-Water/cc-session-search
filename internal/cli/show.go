package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/Suntory-N-Water/cc-session-search/internal/session"
)

const defaultAround = 5

func runShow(ctx context.Context, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("show", flag.ContinueOnError)
	around := flags.Int("around", defaultAround, "number of messages to show before and after")
	tools := flags.Bool("tools", false, "include tool inputs, such as executed commands and edits")
	asJSON := flags.Bool("json", false, "output as JSON")

	ids, err := parseArgs(flags, args, "show [flags] <id>", stdout)
	if err != nil {
		return err
	}
	if len(ids) != 1 || ids[0] == "" {
		return fmt.Errorf("%w: exactly one message id is required", errUsage)
	}
	if *around < 0 {
		return fmt.Errorf("%w: --around must be 0 or greater", errUsage)
	}

	root, err := projectsDir()
	if err != nil {
		return err
	}
	id := ids[0]
	messages, err := session.Show(ctx, root, session.ShowOptions{
		ID:           id,
		Around:       *around,
		IncludeTools: *tools,
	})
	if err != nil {
		return err
	}

	if *asJSON {
		return writeJSON(stdout, struct {
			TargetID string            `json:"target_id"`
			Messages []session.Message `json:"messages"`
		}{
			TargetID: id,
			Messages: messages,
		})
	}

	return writeMessages(stdout, messages, id)
}

// writeMessages は発言を全文で出力する。指定した発言には印を付ける。
func writeMessages(w io.Writer, messages []session.Message, targetID string) error {
	for _, msg := range messages {
		marker := ""
		if msg.ID == targetID {
			marker = "  <<< selected"
		}
		_, err := fmt.Fprintf(
			w,
			"=== %s  %s  %s%s\nid: %s\n\n%s\n\n",
			msg.Time.Local().Format(time.DateTime),
			roleLabels[msg.Role],
			msg.Project,
			marker,
			msg.ID,
			msg.Text,
		)
		if err != nil {
			return err
		}
	}

	return nil
}
