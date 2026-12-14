//go:build !pprof

package pprofutil

import (
	"context"
	"log"
	"strings"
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
	log.Printf("[%s] pprof listener ignored: binary built without -tags pprof", prefix)
}
