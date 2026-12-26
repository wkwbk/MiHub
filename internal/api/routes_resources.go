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

func (rt *Router) withProfile(h func(w http.ResponseWriter, r *http.Request, profileID string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimSpace(r.PathValue("id"))
		profile, found, err := rt.data.GetProfileByID(r.Context(), rawID)
		if err != nil {
			rt.writeInternalFailMessage(w, r, "profiles.lookup", err, "读取订阅组失败")
			return
		}
		if !found || profile == nil {
			writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
			return
		}
		h(w, r, trimmedStr(profile, "id"))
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

	sharesCollection := rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		switch r.Method {
		case http.MethodGet:
			rt.handleProfileSharesList(w, r, profileID)
		case http.MethodPost:
			rt.handleProfileShareCreate(w, r, profileID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	})
	mux.HandleFunc("/api/profiles/{id}/shares", RequireAdmin(authSvc, sharesCollection))
	mux.HandleFunc("/api/profiles/{id}/shares/batch", RequireAdmin(authSvc, rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		if r.Method != http.MethodPost {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		rt.handleProfileSharesBatch(w, r, profileID)
	})))
	mux.HandleFunc("/api/profiles/{id}/shares/{shareId}", RequireAdmin(authSvc, rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		shareID := strings.TrimSpace(r.PathValue("shareId"))
		if shareID == "" {
			writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
			return
		}
		switch r.Method {
		case http.MethodPatch:
			rt.handleProfileSharePatch(w, r, profileID, shareID)
		case http.MethodDelete:
			rt.handleProfileShareDelete(w, r, profileID, shareID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	})))
	mux.HandleFunc("/api/profiles/{id}/shares/{shareId}/ips", RequireAdmin(authSvc, rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		shareID := strings.TrimSpace(r.PathValue("shareId"))
		if shareID == "" {
			writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
			return
		}
		if r.Method != http.MethodGet {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		rt.handleProfileShareIPsList(w, r, profileID, shareID)
	})))
	mux.HandleFunc("/api/profiles/{id}/shares/{shareId}/ips/kick", RequireAdmin(authSvc, rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		shareID := strings.TrimSpace(r.PathValue("shareId"))
		if shareID == "" {
			writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
			return
		}
		if r.Method != http.MethodPost {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		rt.handleProfileShareIPKick(w, r, profileID, shareID)
	})))
	mux.HandleFunc("/api/profiles/{id}/shares/{shareId}/rotate-token", RequireAdmin(authSvc, rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		shareID := strings.TrimSpace(r.PathValue("shareId"))
		if shareID == "" {
			writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
			return
		}
		if r.Method != http.MethodPost {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		rt.handleProfileShareRotateToken(w, r, profileID, shareID)
	})))
	mux.HandleFunc("/api/profiles/{id}/shares/{shareId}/reset-usage", RequireAdmin(authSvc, rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		shareID := strings.TrimSpace(r.PathValue("shareId"))
		if shareID == "" {
			writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
			return
		}
		if r.Method != http.MethodPost {
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		rt.handleProfileShareResetUsage(w, r, profileID, shareID)
	})))
	mux.HandleFunc("/api/profiles/{id}/shares/{rest...}", RequireAdmin(authSvc, rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		if strings.Trim(strings.TrimSpace(r.PathValue("rest")), "/") == "" {
			switch r.Method {
			case http.MethodGet:
				rt.handleProfileSharesList(w, r, profileID)
			case http.MethodPost:
				rt.handleProfileShareCreate(w, r, profileID)
			default:
				writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			}
			return
		}
		writeFailMessage(w, http.StatusNotFound, "分享接口路由不存在")
	})))

	membersCollection := rt.requireMaster(rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		switch r.Method {
		case http.MethodGet:
			rt.handleProfileMembersList(w, r, profileID)
		case http.MethodPost:
			rt.handleProfileMemberAdd(w, r, profileID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}))
	mux.HandleFunc("/api/profiles/{id}/members", RequireAdmin(authSvc, membersCollection))
	mux.HandleFunc("/api/profiles/{id}/members/{memberId}", RequireAdmin(authSvc, rt.requireMaster(rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		memberID := strings.TrimSpace(r.PathValue("memberId"))
		if memberID == "" {
			writeFailMessage(w, http.StatusNotFound, "接口不存在")
			return
		}
		switch r.Method {
		case http.MethodPatch:
			rt.handleProfileMemberPatch(w, r, profileID, memberID)
		case http.MethodDelete:
			rt.handleProfileMemberRemove(w, r, profileID, memberID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}))))
	mux.HandleFunc("/api/profiles/{id}/members/{rest...}", RequireAdmin(authSvc, rt.requireMaster(rt.withProfile(func(w http.ResponseWriter, r *http.Request, profileID string) {
		if strings.Trim(strings.TrimSpace(r.PathValue("rest")), "/") == "" {
			switch r.Method {
			case http.MethodGet:
				rt.handleProfileMembersList(w, r, profileID)
			case http.MethodPost:
				rt.handleProfileMemberAdd(w, r, profileID)
			default:
				writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			}
			return
		}
		writeFailMessage(w, http.StatusNotFound, "接口不存在")
	}))))
	mux.HandleFunc("/api/profiles/{id}", RequireAdmin(authSvc, func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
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
		writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
	}))
}

func (rt *Router) registerMemberRoutes(mux *http.ServeMux, authSvc *auth.Service) {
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

	mux.HandleFunc("/api/members", RequireAdmin(authSvc, rt.requireMaster(listOrCreate)))
	mux.HandleFunc("/api/members/{id}", RequireAdmin(authSvc, rt.requireMaster(func(w http.ResponseWriter, r *http.Request) {
		memberID := strings.TrimSpace(r.PathValue("id"))
		if memberID == "" {
			writeFailMessage(w, http.StatusNotFound, "成员不存在")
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
	mux.HandleFunc("/api/members/{id}/reset-traffic", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		memberID := strings.TrimSpace(r.PathValue("id"))
		if memberID == "" {
			writeFailMessage(w, http.StatusNotFound, "成员不存在")
			return
		}
		rt.handleGlobalMemberResetTraffic(w, r, memberID)
	}))))
	mux.HandleFunc("/api/members/{id}/kick", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		memberID := strings.TrimSpace(r.PathValue("id"))
		if memberID == "" {
			writeFailMessage(w, http.StatusNotFound, "成员不存在")
			return
		}
		rt.handleGlobalMemberKick(w, r, memberID)
	}))))
	mux.HandleFunc("/api/members/{id}/traffic-history", RequireAdmin(authSvc, rt.requireMaster(allowMethod(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		memberID := strings.TrimSpace(r.PathValue("id"))
		if memberID == "" {
			writeFailMessage(w, http.StatusNotFound, "成员不存在")
			return
		}
		rt.handleGlobalMemberTrafficHistory(w, r, memberID)
	}))))
	mux.HandleFunc("/api/members/", RequireAdmin(authSvc, rt.requireMaster(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/members/" {
			listOrCreate(w, r)
			return
		}
		writeFailMessage(w, http.StatusNotFound, "接口不存在")
	})))
}
