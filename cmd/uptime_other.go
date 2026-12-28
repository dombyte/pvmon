//go:build !linux

package main

import "time"

// hostUptime is unknown here: the server does not wait for the clock.
func hostUptime() (time.Duration, bool) { return 0, false }
