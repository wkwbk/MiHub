package api

import (
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
)

func allowMethod(method string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		h(w, r)
	}
}

func (rt *Router) requireMaster(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if rt.master == nil {
			writeFailMessage(w, http.StatusServiceUnavailable, "Agent Hub 服务未初始化")
			return
		}
		h(w, r)
	}
}

func (rt *Router) registerResourceCRUDRoutes(mux *http.ServeMux, authSvc *auth.Service, cfg resourceConfig) {
	mux.HandleFunc(cfg.basePath, RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if cfg.kind == kindNode {
				rt.handleNodesList(w, r)
				return
			}
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		case http.MethodPost:
			rt.handleResourceCreate(w, r, cfg)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}))
	mux.HandleFunc(cfg.basePath+"/batch", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.handleResourceBatch(w, r, cfg)
	})))
	mux.HandleFunc(cfg.basePath+"/batch-delete", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.handleResourceBatchDelete(w, r, cfg)
	})))
	mux.HandleFunc(cfg.basePath+"/batch-tags", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.handleResourceBatchTags(w, r, cfg)
	})))
	mux.HandleFunc(cfg.basePath+"/batch-rename", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.handleResourceBatchRename(w, r, cfg)
	})))
	mux.HandleFunc(cfg.basePath+"/reorder", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.handleResourceReorder(w, r, cfg)
	})))
	mux.HandleFunc(cfg.basePath+"/{id}", RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			writeFailMessage(w, http.StatusNotFound, cfg.notFoundMsg)
			return
		}
		switch r.Method {
		case http.MethodPatch:
			rt.handleResourcePatch(w, r, cfg, id)
		case http.MethodDelete:
			rt.handleResourceDelete(w, r, cfg, id)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}))
	mux.HandleFunc(cfg.basePath+"/", RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == cfg.basePath+"/" {
			switch r.Method {
			case http.MethodGet:
				if cfg.kind == kindNode {
					rt.handleNodesList(w, r)
					return
				}
				writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			case http.MethodPost:
				rt.handleResourceCreate(w, r, cfg)
			default:
				writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			}
			return
		}
		if r.Method != http.MethodPost && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		writeFailMessage(w, http.StatusNotFound, cfg.notFoundMsg)
	}))
}

func (rt *Router) registerProfileRoutes(mux *http.ServeMux, authSvc *auth.Service) {
	mux.HandleFunc("/api/profiles", RequireAdmin(authSvc, allowMethod(http.MethodPost, rt.handleProfileCreate)))
	mux.HandleFunc("/api/profiles/batch", RequireAdmin(authSvc, allowMethod(http.MethodPost, rt.handleProfileBatch)))
	mux.HandleFunc("/api/profiles/batch-delete", RequireAdmin(authSvc, allowMethod(http.MethodPost, rt.handleProfileBatchDelete)))
	mux.HandleFunc("/api/profiles/batch-tags", RequireAdmin(authSvc, allowMethod(http.MethodPost, rt.handleProfileBatchTags)))
	mux.HandleFunc("/api/profiles/batch-rename", RequireAdmin(authSvc, allowMethod(http.MethodPost, rt.handleProfileBatchRename)))
	mux.HandleFunc("/api/profiles/reorder", RequireAdmin(authSvc, allowMethod(http.MethodPost, rt.handleProfileReorder)))
	mux.HandleFunc("/api/profiles/preview-self-hosted-source", RequireAdmin(authSvc, allowMethod(http.MethodPost, rt.handleProfilePreviewSelfHostedSource)))

	mux.HandleFunc("/api/profiles/{id}", RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			writeFailMessage(w, http.StatusNotFound, "方案不存在")
			return
		}
		switch r.Method {
		case http.MethodPatch:
			rt.handleProfilePatch(w, r, id)
		case http.MethodDelete:
			rt.handleProfileDelete(w, r, id)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}))
	mux.HandleFunc("/api/profiles/", RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/profiles/" {
			if r.Method == http.MethodPost {
				rt.handleProfileCreate(w, r)
				return
			}
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		if r.Method != http.MethodPost && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		writeFailMessage(w, http.StatusNotFound, "方案不存在")
	}))
}

func (rt *Router) registerMemberRoutes(mux *http.ServeMux, authSvc *auth.Service) {
	registerForPrefix := func(prefix string) {
		listOrCreate := func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet:
				rt.handleGlobalMembersList(w, r)
			case http.MethodPost:
				rt.handleGlobalMemberCreate(w, r)
			default:
				writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			}
		}

		mux.HandleFunc(prefix, RequireAdmin(authSvc, rt.requireMaster(listOrCreate)))
		mux.HandleFunc(prefix+"/{id}", RequireAdmin(authSvc, rt.requireMaster(func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			switch r.Method {
			case http.MethodPatch:
				rt.handleGlobalMemberPatch(w, r, memberID)
			case http.MethodDelete:
				rt.handleGlobalMemberDelete(w, r, memberID)
			default:
				writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			}
		})))
		mux.HandleFunc(prefix+"/{id}/rotate-token", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			rt.handleGlobalMemberRotateToken(w, r, memberID)
		}))))
		mux.HandleFunc(prefix+"/{id}/reset-traffic", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			rt.handleGlobalMemberResetTraffic(w, r, memberID)
		}))))
		mux.HandleFunc(prefix+"/{id}/reset-usage", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			rt.handleGlobalMemberResetUsage(w, r, memberID)
		}))))
		mux.HandleFunc(prefix+"/{id}/kick", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			rt.handleGlobalMemberKick(w, r, memberID)
		}))))
		mux.HandleFunc(prefix+"/{id}/traffic-history", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			rt.handleGlobalMemberTrafficHistory(w, r, memberID)
		}))))
		mux.HandleFunc(prefix+"/{id}/sub-ips", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			rt.handleGlobalMemberSubIPsList(w, r, memberID)
		}))))
		mux.HandleFunc(prefix+"/{id}/sub-ips/kick", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			memberID := strings.TrimSpace(r.PathValue("id"))
			if memberID == "" {
				writeFailMessage(w, http.StatusNotFound, "用户不存在")
				return
			}
			rt.handleGlobalMemberSubIPKick(w, r, memberID)
		}))))
		mux.HandleFunc(prefix+"/", RequireAdmin(authSvc, rt.requireMaster(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == prefix+"/" {
				listOrCreate(w, r)
				return
			}
			writeFailMessage(w, http.StatusNotFound, "接口不存在")
		})))
	}

	registerForPrefix("/api/members")
}
