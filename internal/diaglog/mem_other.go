//go:build !linux && !darwin

package diaglog

func processMemory() (string, uint64, bool) { return "", 0, false }
