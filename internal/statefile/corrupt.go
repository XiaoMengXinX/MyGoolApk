package statefile

import (
	"os"
	"time"
)

// PreserveCorrupt moves an unreadable state file out of the way before it is replaced.
func PreserveCorrupt(path string) error {
	return os.Rename(path, RecoveryPath(path))
}

func RecoveryPath(path string) string {
	return path + ".corrupt-" + time.Now().UTC().Format("20060102T150405.000000000Z")
}
