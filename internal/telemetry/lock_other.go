//go:build !unix && !windows

package telemetry

import (
	"errors"
	"os"
)

func lockState(string) (*os.File, error) {
	return nil, errors.New("telemetry storage is unavailable on this platform")
}
