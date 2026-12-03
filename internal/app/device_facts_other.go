//go:build !darwin && !android

package app

import "app/internal/diaglog"

func deviceFacts() []diaglog.Field { return nil }
