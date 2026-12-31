//go:build !linux

package util

// readMachine knows nothing of the machine outside Linux: the clock counts as right, and
// readings that wait do not survive a restart.
func readMachine() Machine { return Machine{Synced: true} }

func readBootID() string { return "" }
