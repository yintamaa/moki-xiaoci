package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/pairing"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

// SetDesktopPanel enables a hint on a phone paired to a secondary computer.
// Its own authorization and data remain on that computer.
func (s *Server) SetDesktopPanel(panel http.RoundTripper) { s.desktopPanel = panel }

// UsesSharedDesktop checks the local selector only. Never probe another
// computer from this callback: concurrent joins could otherwise form a cycle.
func (s *Server) UsesSharedDesktop(parent context.Context) (bool, error) {
	if s.desktopPanel == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()
	v, err := desktopTarget(ctx, s.desktopPanel, false)
	return v.Scope != "" && !v.TasksOnly, err
}

func (s *Server) desktopHint(r *http.Request, info map[string]any) {
	grant, paired := r.Context().Value(grantKey{}).(pairedGrant)
	if s.desktopPanel == nil || !paired || grant.desktop {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 400*time.Millisecond)
	defer cancel()
	target, err := desktopTarget(ctx, s.desktopPanel, false)
	if err == nil && target.Scope != "" && target.State != workbench.Revoked {
		info["receivesElsewhere"] = true
		if label := pairing.DisplayName(target.SharedName); label != "" {
			info["sharedWorkspaceName"] = label
		}
	}
}

type computerView struct {
	DisplayName   string `json:"display_name,omitempty"`
	WorkspaceHost bool   `json:"workspace_host,omitempty"`
	ThisComputer  bool   `json:"this_computer,omitempty"`
}

func (s *Server) computerView(r *http.Request, name string) computerView {
	if name == "" {
		return computerView{}
	}
	var label computerView
	if s.ComputerLabel != nil {
		label.DisplayName, label.WorkspaceHost = s.ComputerLabel(name)
	}
	label.ThisComputer = label.WorkspaceHost && directLocalRequest(r) || workbench.Computer(r.Context()) == name
	return label
}

// Browser serves the local application assets. Only an explicit, scoped API
// path may reach the selected workbench. Ordinary /api requests, including
// those sent by old tabs, always stay local. Native apps connect directly
// to their own authorized workbench, outside this mux.
func (s *Server) Browser(panel http.RoundTripper) http.Handler {
	local := s.Handler()
	if panel == nil {
		return local
	}
	proxy := workbench.Proxy(panel, func(w http.ResponseWriter, r *http.Request, _ error) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			workbench.WriteUnconfirmed(w, http.StatusBadGateway, "未收到工作台回执，请先核对原会话，避免重复提交。")
			return
		}
		workbench.WriteError(w, http.StatusServiceUnavailable, "本机连接暂不可用，请重试。")
	})
	target := func(ctx context.Context, check bool) (workbench.Destination, error) {
		v, err := desktopTarget(ctx, panel, check)
		v.LocalHref = "/?local=1"
		if s.HostsDesktops != nil {
			v.HostsDesktops = s.HostsDesktops()
		}
		if s.WorkspaceName != nil {
			v.LocalName = s.WorkspaceName()
		}
		if v.State == workbench.Local {
			v.Name = v.LocalName
		}
		return v, err
	}
	desktop := LocalPanel(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		site := r.Header.Get("Sec-Fetch-Site")
		if site != "" && site != "same-origin" && site != "none" || r.Header.Get("Upgrade") != "" {
			workbench.WriteError(w, 403, "请在本机打开工作台。")
			return
		}
		if r.URL.Path == "/api/desktop-workspace" && r.Method == http.MethodGet {
			v, err := target(r.Context(), true)
			if err != nil {
				workbench.WriteError(w, 503, "暂时无法确认本机连接，请重试。")
				return
			}
			writeJSON(w, v)
			return
		}
		_, endpoint, ok := workbench.Parse(r.URL)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if endpoint == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			local.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if site != "same-origin" || r.Header.Get("Origin") == "" {
				workbench.WriteError(w, http.StatusForbidden, "请从本机工作台操作。")
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
	tracked := s.TrackWrites(desktop)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A page may accidentally use a root-relative URL for an attachment
		// or a form. Keep that request out of a different workspace. A
		// referrer is optional and never grants access.
		if wrongWorkspace(r) {
			workbench.WriteError(w, 409, "页面和工作台不一致，请重新打开工作台。")
			return
		}
		switch {
		case r.URL.Path == "/api/desktop-workspace" || strings.HasPrefix(r.URL.Path, "/desk/"):
			tracked.ServeHTTP(w, r)
			return
		case r.URL.Path == "/" && r.Method == http.MethodGet && directLocalRequest(r) &&
			r.URL.Query().Get("local") != "1" && r.URL.Query().Get("access_token") == "" && r.Header.Get("Authorization") == "":
			w.Header().Set("Cache-Control", "no-store")
			v, err := target(r.Context(), false)
			if err != nil {
				// Let the same local UI recover, but never silently substitute
				// this computer's data for an unknown destination.
				s.desktopUnavailable(w)
				return
			}
			if !v.TasksOnly && v.Scope != "" {
				// Replace the fragment as well. A local task ID may mean
				// something entirely different on the selected workbench.
				http.Redirect(w, r, v.Href+"#/today", http.StatusTemporaryRedirect)
				return
			}
		}
		local.ServeHTTP(w, r)
	})
}

func wrongWorkspace(r *http.Request) bool {
	if r.URL.Path == "/api/desktop-workspace" || (!strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/desk/")) {
		return false
	}
	ref, err := url.Parse(r.Referer())
	if err != nil || ref.Host != r.Host {
		return false
	}
	from, _, scoped := workbench.Parse(ref)
	to, endpoint, _ := workbench.Parse(r.URL)
	return scoped && from != to && endpoint != "/"
}

func (s *Server) desktopUnavailable(w http.ResponseWriter) {
	var page []byte
	if s.Static != nil {
		page, _ = fs.ReadFile(s.Static, "index.html")
	}
	if len(page) == 0 {
		page = []byte(`<!doctype html><meta charset="utf-8"><title>小刺</title><p>暂时无法确认工作台。</p><a href="/">重试</a> · <a href="/?local=1">打开本机工作台</a>`)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Retry-After", "2")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write(page)
}

// The private node keeps the device identity and the active target, including
// across a Hub hot upgrade. An older resident process can only report which
// workspace needs an update. Never read its private key or assume permission.
func desktopTarget(parent context.Context, panel http.RoundTripper, check bool) (workbench.Destination, error) {
	wait := 2 * time.Second
	if check {
		wait = 8 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, wait)
	defer cancel()
	get := func(path string, out any) (bool, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://node/"+path, nil)
		if err != nil {
			return false, err
		}
		r.Header.Set("X-Lifeagent-Admin", "1")
		res, err := panel.RoundTrip(r)
		if err != nil {
			return false, err
		}
		defer res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return false, nil
		}
		if res.StatusCode != http.StatusOK {
			return false, errors.New("本机执行器未就绪")
		}
		return true, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
	}
	path := "desktop-target"
	if check {
		path = "desktop-status"
	}
	var v workbench.Destination
	if ok, err := get(path, &v); err != nil || ok {
		return v, err
	}
	var old struct {
		Name, Active string
		Peers        []struct{ ID, Name string }
	}
	if ok, err := get("api/this-node", &old); err != nil {
		return v, err
	} else if !ok {
		return v, errors.New("本机连接尚未就绪")
	}
	for _, p := range old.Peers {
		if p.ID != "" && p.ID == old.Active && p.ID != "local" && p.ID != "legacy" {
			v = workbench.Remote(p.ID, pairing.WorkspaceLabel(p.Name), false)
			v.State = workbench.Unsupported
			v.RestartLocal = true
			v.ComputerName = old.Name
			return v, nil
		}
	}
	return workbench.Destination{State: workbench.Local}, nil
}
