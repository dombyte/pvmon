package main

import (
	"syscall"
	"time"
)

// hostUptime is the time since the machine booted, also inside a container.
func hostUptime() (time.Duration, bool) {
	var info syscall.Sysinfo_t
	err := syscall.Sysinfo(&info)
	return time.Duration(info.Uptime) * time.Second, err == nil
}
