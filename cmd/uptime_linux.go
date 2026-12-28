package main

import (
	"syscall"
	"time"
)

// hostUptime is the time since the machine booted, also inside a container.
func hostUptime() (time.Duration, bool) {
	var info syscall.Sysinfo_t
	if err := syscall.Sysinfo(&info); err != nil {
		return 0, false
	}
	return time.Duration(info.Uptime) * time.Second, true
}
