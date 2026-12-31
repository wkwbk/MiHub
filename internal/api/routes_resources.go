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

func (rt *Router) registerSubUserRoutes(mux *http.ServeMux, authSvc *auth.Service) {
	prefix := "/api/sub-users"
	listOrCreate := func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			rt.handleSubUsersList(w, r)
		case http.MethodPost:
			rt.handleSubUserCreate(w, r)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}

	mux.HandleFunc(prefix, RequireAdmin(authSvc, listOrCreate))
	mux.HandleFunc(prefix+"/{id}", RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		if userID == "" {
			writeFailMessage(w, http.StatusNotFound, "用户不存在")
			return
		}
		switch r.Method {
		case http.MethodGet:
			rt.handleSubUserGet(w, r, userID)
		case http.MethodPatch, http.MethodPut:
			rt.handleSubUserPatch(w, r, userID)
		case http.MethodDelete:
			rt.handleSubUserDelete(w, r, userID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}))
	mux.HandleFunc(prefix+"/{id}/rotate-token", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		if userID == "" {
			writeFailMessage(w, http.StatusNotFound, "用户不存在")
			return
		}
		rt.handleSubUserRotateToken(w, r, userID)
	})))
	mux.HandleFunc(prefix+"/{id}/reset-usage", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		if userID == "" {
			writeFailMessage(w, http.StatusNotFound, "用户不存在")
			return
		}
		rt.handleSubUserResetUsage(w, r, userID)
	})))
	mux.HandleFunc(prefix+"/{id}/sub-ips", RequireAdmin(authSvc, allowMethod(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		if userID == "" {
			writeFailMessage(w, http.StatusNotFound, "用户不存在")
			return
		}
		rt.handleSubUserIPsList(w, r, userID)
	})))
	mux.HandleFunc(prefix+"/{id}/sub-ips/kick", RequireAdmin(authSvc, allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		if userID == "" {
			writeFailMessage(w, http.StatusNotFound, "用户不存在")
			return
		}
		rt.handleSubUserIPKick(w, r, userID)
	})))
	mux.HandleFunc(prefix+"/", RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == prefix+"/" {
			listOrCreate(w, r)
			return
		}
		writeFailMessage(w, http.StatusNotFound, "接口不存在")
	}))
}
