package agent

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/probe"
)

func (s *MasterServer) handleProbeCores(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.coreMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "core manager unavailable")
		return
	}
	st := s.coreMgr.Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"engines":        st.Engines,
		"githubProxy":    st.GitHubProxy,
		"hasGithubToken": st.HasGitHubToken,
		"envGithubToken": st.EnvGitHubToken,
	})
}

func (s *MasterServer) handleProbeCoreSubroutes(w http.ResponseWriter, r *http.Request) {
	if s.coreMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "core manager unavailable")
		return
	}
	sub := strings.TrimPrefix(r.URL.Path, "/api/v1/probe/cores/")
	sub = strings.Trim(sub, "/")

	switch sub {
	case "settings":
		if r.Method != http.MethodPut && r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			GitHubProxy string  `json:"githubProxy"`
			GitHubToken *string `json:"githubToken"`
			ClearToken  bool    `json:"clearToken"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		updateToken := false
		tokenVal := ""
		if req.ClearToken {
			updateToken = true
			tokenVal = ""
		} else if req.GitHubToken != nil && strings.TrimSpace(*req.GitHubToken) != "" {
			updateToken = true
			tokenVal = *req.GitHubToken
		}
		if err := s.coreMgr.UpdateSettings(req.GitHubProxy, tokenVal, updateToken); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		st := s.coreMgr.Status()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"engines":        st.Engines,
			"githubProxy":    st.GitHubProxy,
			"hasGithubToken": st.HasGitHubToken,
			"envGithubToken": st.EnvGitHubToken,
		})

	case "releases":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		q := r.URL.Query()
		engine := strings.TrimSpace(q.Get("engine"))
		if engine == "" {
			engine = probe.EngineSingBox
		}
		includePrerelease := strings.EqualFold(q.Get("prerelease"), "true") || q.Get("prerelease") == "1"
		forceRefresh := strings.EqualFold(q.Get("refresh"), "true") || q.Get("refresh") == "1"

		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		releases, err := s.coreMgr.ListRemoteReleases(ctx, engine, includePrerelease, forceRefresh)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  true,
			"engine":   engine,
			"releases": releases,
		})

	case "install":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Engine   string `json:"engine"`
			Version  string `json:"version"`
			Activate *bool  `json:"activate"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		activate := true
		if req.Activate != nil {
			activate = *req.Activate
		}
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		installedVer, err := s.coreMgr.InstallVersion(ctx, req.Engine, req.Version, activate)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		st := s.coreMgr.Status()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"version":        installedVer,
			"engines":        st.Engines,
			"githubProxy":    st.GitHubProxy,
			"hasGithubToken": st.HasGitHubToken,
			"envGithubToken": st.EnvGitHubToken,
		})

	case "activate":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Engine  string `json:"engine"`
			Version string `json:"version"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := s.coreMgr.ActivateVersion(req.Engine, req.Version); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		st := s.coreMgr.Status()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"engines":        st.Engines,
			"githubProxy":    st.GitHubProxy,
			"hasGithubToken": st.HasGitHubToken,
			"envGithubToken": st.EnvGitHubToken,
		})

	case "uninstall":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Engine  string `json:"engine"`
			Version string `json:"version"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := s.coreMgr.UninstallVersion(req.Engine, req.Version); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		st := s.coreMgr.Status()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"engines":        st.Engines,
			"githubProxy":    st.GitHubProxy,
			"hasGithubToken": st.HasGitHubToken,
			"envGithubToken": st.EnvGitHubToken,
		})

	default:
		writeError(w, http.StatusNotFound, "unknown probe core endpoint")
	}
}
