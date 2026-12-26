package appmgr

import (
	"net/http"
	"strings"

	"os-backend/internal/common"
)

// RegisterRoutes mounts the application manager API under /api/appmgr.
// wrap is provided by the server package so calls participate in audit logging.
func (s *Service) RegisterRoutes(mux *http.ServeMux, wrap func(string, common.Handler) http.HandlerFunc) {
	if wrap == nil {
		wrap = func(_ string, fn common.Handler) http.HandlerFunc { return common.Wrap("appmgr", fn, nil) }
	}
	allowWrite := func(r *http.Request, key string) error {
		ok, _ := s.writeLimit.Allow(common.ClientIP(r) + ":" + key)
		if !ok {
			return common.NewAPIError(429, "操作过于频繁，请稍后重试")
		}
		return nil
	}

	mux.HandleFunc("GET /api/appmgr/status", wrap("app_status", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return s.Status(), nil
	}))
	mux.HandleFunc("GET /api/appmgr/apps", wrap("app_list", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return s.ListApps()
	}))
	mux.HandleFunc("POST /api/appmgr/apps", wrap("app_create", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in AppInput
		if err := common.DecodeJSON(w, r, &in); err != nil {
			return nil, err
		}
		return s.CreateApp(in)
	}))

	mux.HandleFunc("GET /api/appmgr/apps/{id}", wrap("app_get", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.GetApp(r.PathValue("id"))
	}))
	mux.HandleFunc("PUT /api/appmgr/apps/{id}", wrap("app_update", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in AppInput
		if err := common.DecodeJSON(w, r, &in); err != nil {
			return nil, err
		}
		return s.UpdateApp(r.PathValue("id"), in)
	}))
	mux.HandleFunc("DELETE /api/appmgr/apps/{id}", wrap("app_delete", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.DeleteApp(r.PathValue("id"))
	}))
	mux.HandleFunc("GET /api/appmgr/apps/{id}/nginx", wrap("app_nginx", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.GetNginxConfig(r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/appmgr/apps/{id}/deploy", wrap("app_deploy", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := allowWrite(r, "deploy"); err != nil {
			return nil, err
		}
		return s.Deploy(r.PathValue("id"), "manual")
	}))
	mux.HandleFunc("POST /api/appmgr/apps/{id}/rollback", wrap("app_rollback", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := allowWrite(r, "rollback"); err != nil {
			return nil, err
		}
		var body struct {
			ReleaseID string `json:"releaseId"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Rollback(r.PathValue("id"), strings.TrimSpace(body.ReleaseID))
	}))
	mux.HandleFunc("POST /api/appmgr/apps/{id}/start", wrap("app_start", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.Start(r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/appmgr/apps/{id}/stop", wrap("app_stop", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.Stop(r.PathValue("id"))
	}))
	mux.HandleFunc("GET /api/appmgr/apps/{id}/releases", wrap("app_releases", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.ListReleases(r.PathValue("id"))
	}))
	mux.HandleFunc("GET /api/appmgr/apps/{id}/deployments", wrap("app_deployments", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.ListDeployments(r.PathValue("id"))
	}))

	mux.HandleFunc("GET /api/appmgr/deployments", wrap("app_deployments", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return s.ListDeployments("")
	}))
	mux.HandleFunc("GET /api/appmgr/deployments/{id}", wrap("app_deployment_get", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.GetDeployment(r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/appmgr/webhooks/{id}", wrap("app_webhook", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := allowWrite(r, "webhook"); err != nil {
			return nil, err
		}
		return s.Deploy(r.PathValue("id"), "webhook")
	}))
}
