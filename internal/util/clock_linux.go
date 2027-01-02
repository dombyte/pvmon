package util

import (
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Kernel clock states (adjtimex(2)) and clocks (clock_gettime(2)).
const (
	clockBoottime = 7 // CLOCK_BOOTTIME: since the boot, suspend included

	timeError = 5    // TIME_ERROR: not synchronised
	staUnsync = 0x40 // STA_UNSYNC
)

func readBootID() string { return readID("/proc/sys/kernel/random/boot_id") }

// readID returns an ID that changes with every boot, "" when it cannot be read.
func readID(path string) string {
	id, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(id))
}

// readMachine reads the time since the boot and the state of the kernel clock. What cannot
// be read stays zero: no time, not synchronised.
func readMachine() Machine {
	var m Machine
	// Not /proc/uptime: LXC replaces it with the uptime of the container, not of the boot.
	var ts syscall.Timespec
	_, _, errno := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, clockBoottime,
		uintptr(unsafe.Pointer(&ts)), 0)
	if errno == 0 {
		m.Up = time.Duration(ts.Nano())
	}
	var tx syscall.Timex // Modes 0: read only
	state, err := syscall.Adjtimex(&tx)
	m.Synced = err == nil && state != timeError && tx.Status&staUnsync == 0
	return m
}
