package diaglog

import "syscall"

// processMemory is the peak resident set: Darwin reports no current one
// without Mach calls.
func processMemory() (string, uint64, bool) {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return "", 0, false
	}
	return "peak_rss", uint64(u.Maxrss), true
}
