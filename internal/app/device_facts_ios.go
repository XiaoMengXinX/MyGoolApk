//go:build ios

package app

import (
	"fmt"

	"github.com/ebitengine/purego/objc"

	"app/internal/diaglog"
)

func deviceFacts() []diaglog.Field {
	info := objc.ID(objc.GetClass("NSProcessInfo")).Send(objc.RegisterName("processInfo"))
	memory := objc.Send[uint64](info, objc.RegisterName("physicalMemory"))
	return []diaglog.Field{{Key: "memory", Value: fmt.Sprintf("%d MB", memory>>20)}}
}
