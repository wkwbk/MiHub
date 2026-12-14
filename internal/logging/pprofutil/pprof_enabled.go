//go:build pprof

package pprofutil

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/pprof"
	"strings"
	"time"
)

// StartOptionalPprofServer starts a dedicated net/http/pprof listener when addr is non-empty
// and gracefully shuts it down when ctx is cancelled.
func StartOptionalPprofServer(ctx context.Context, addr, tag string) {
	listenAddr := strings.TrimSpace(addr)
	if listenAddr == "" {
		return
	}
	prefix := strings.TrimSpace(tag)
	if prefix == "" {
		prefix = "mihub"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	go func() {
		log.Printf("[%s] pprof server listening on http://%s/debug/pprof/", prefix, listenAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[%s] pprof server stopped: %v", prefix, err)
		}
	}()
}
