package main

import (
	"fmt"
	"time"

	"github.com/dombyte/pvmon/internal/app"
)

// bookAfter is how long the server only shows readings after its start, so that a board
// without a battery clock can get the time first (SPEC.md section 5.2).
const bookAfter = 5 * time.Minute

// runServe runs the server until a signal (exit 0) or a fatal error (exit 1).
func runServe(e env) error {
	fs, cfg := newFlags("serve", e.stderr)
	if err := fs.Parse(e.args); err != nil || fs.NArg() > 0 {
		return fmt.Errorf("serve [-config path]: %w", errUsage)
	}
	l, err := loadConfig(*cfg)
	if err != nil {
		return err
	}
	return app.Serve(e.ctx, app.ServeOptions{
		Loaded: l, Build: e.build, Stdout: e.stdout, BookAfter: bookAfter,
	})
}
