//go:build !pprof

package pprofutil

import (
	"context"
	"strings"

	"github.com/wkwbk/MiHub/internal/logging"
)

// StartOptionalPprofServer logs a notice when pprof is requested on a binary built without -tags pprof.
func StartOptionalPprofServer(_ context.Context, addr, tag string) {
	if strings.TrimSpace(addr) == "" {
		return
	}
	prefix := strings.TrimSpace(tag)
	if prefix == "" {
		prefix = "mihub"
	}
	logging.Module("system").Warn("pprof listener ignored", "op", "pprof.disabled", "tag", prefix)
}
