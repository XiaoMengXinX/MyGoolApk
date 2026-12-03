//go:build darwin && !ios

package app

import (
	"fmt"

	"golang.org/x/sys/unix"

	"app/internal/diaglog"
)

func deviceFacts() []diaglog.Field {
	var facts []diaglog.Field
	if v, err := unix.Sysctl("machdep.cpu.brand_string"); err == nil {
		facts = append(facts, diaglog.Field{Key: "cpu", Value: v})
	}
	if v, err := unix.SysctlUint64("hw.memsize"); err == nil {
		facts = append(facts, diaglog.Field{Key: "memory", Value: fmt.Sprintf("%d MB", v>>20)})
	}
	return facts
}
