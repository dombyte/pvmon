package main

import (
	"fmt"
	"time"

	"github.com/dombyte/pvmon/internal/app"
)

// bookAfter is how long after a boot the server only shows readings, so that a board
// without a battery clock can get the time first (SPEC.md section 5.2).
const bookAfter = 5 * time.Minute

// bookDelay is what is left of bookAfter. A restart of the server or a container on a
// running machine waits for nothing: its clock was set long ago.
func bookDelay(up time.Duration, known bool) time.Duration {
	if !known {
		return 0
	}
	return max(0, bookAfter-up)
}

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
		Loaded: l, Build: e.build, Stdout: e.stdout, BookAfter: bookDelay(hostUptime()),
	})
}
