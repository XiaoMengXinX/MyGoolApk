package diaglog

import (
	"os"
	"strconv"
	"strings"
)

// processMemory is the resident set, which Android's own tools report.
func processMemory() (string, uint64, bool) {
	b, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return "", 0, false
	}
	fields := strings.Fields(string(b))
	if len(fields) < 2 {
		return "", 0, false
	}
	pages, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return "rss", pages * uint64(os.Getpagesize()), true
}
