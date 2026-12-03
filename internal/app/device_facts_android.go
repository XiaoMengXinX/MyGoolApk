//go:build android

package app

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"app/internal/diaglog"
)

// deviceFacts reads the build properties and memory a log needs to tell
// devices apart. It runs a process, so it is called off the graph.
func deviceFacts() []diaglog.Field {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var facts []diaglog.Field
	if out, err := exec.CommandContext(ctx, "/system/bin/getprop").Output(); err == nil {
		props := make(map[string]string)
		for line := range bytes.Lines(out) {
			// [ro.build.version.sdk]: [36]
			key, value, ok := strings.Cut(strings.TrimSpace(string(line)), "]: [")
			if ok {
				props[strings.TrimPrefix(key, "[")] = strings.TrimSuffix(value, "]")
			}
		}
		for _, p := range []struct{ key, prop string }{
			{"manufacturer", "ro.product.manufacturer"}, {"product", "ro.product.device"},
			{"sdk", "ro.build.version.sdk"}, {"security_patch", "ro.build.version.security_patch"},
			{"rom", "ro.build.display.id"}, {"abi", "ro.product.cpu.abi"},
		} {
			if v := props[p.prop]; v != "" {
				facts = append(facts, diaglog.Field{Key: p.key, Value: v})
			}
		}
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			if v, ok := strings.CutPrefix(scanner.Text(), "MemTotal:"); ok {
				facts = append(facts, diaglog.Field{Key: "memory", Value: strings.TrimSpace(v)})
				break
			}
		}
	}
	return facts
}
