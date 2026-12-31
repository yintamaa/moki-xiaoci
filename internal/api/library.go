package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	kb "github.com/yintamaa/life-agent/internal/knowledge"
	"github.com/yintamaa/life-agent/internal/store"
)

func (s *Server) registerLibrary(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/library", s.library)
	mux.HandleFunc("POST /api/library/{action}", workbenchManagement(s.changeLibrary))
}

func (s *Server) changeLibrary(w http.ResponseWriter, r *http.Request) {
	var form struct {
		ID, Link, Kind, Project string
		Enabled                 bool
	}
	if !studioBody(w, r, &form) {
		return
	}
	ctx := r.Context()
	action := r.PathValue("action")
	var err error
	switch action {
	case "preview":
		child, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		inv, e := kb.Discover(child, form.Link, form.Kind)
		if e != nil {
			writeErr(w, 400, e.Error())
			return
		}
		writeJSON(w, inv)
		return
	case "add":
		form.ID, err = s.Store.AddLink(ctx, store.LibrarySource{Link: form.Link, Kind: form.Kind, Project: form.Project})
	case "sync", "pause", "remove":
		err = s.Store.LinkAction(ctx, form.ID, action)
	case "history":
		err = s.Store.SetGitHistory(ctx, form.ID, form.Enabled)
	case "auto":
		value := "no"
		if form.Enabled {
			if !s.workOK(w) {
				return
			}
			if _, ok, reason := s.Work.AssistantReady(ctx); !ok {
				writeErr(w, 400, reason)
				return
			}
			value = "yes"
		}
		err = s.Store.SetCursor(ctx, "library", "ai", value)
	case "retry":
		err = s.Store.RetryReport(ctx, form.ID)
	default:
		writeErr(w, 404, "无此操作")
		return
	}
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.Notify("knowledge")
	writeJSON(w, map[string]string{"id": form.ID})
}

func matchArticle(a store.Article, q string) bool {
	if q == "" || strings.Contains(strings.ToLower(a.Title+"\n"+a.Body+"\n"+a.Project+"\n"+a.Source), q) {
		return true
	}
	for _, c := range a.Sources {
		if strings.Contains(strings.ToLower(c.Link+"\n"+c.File+"\n"+c.Title), q) {
			return true
		}
	}
	return false
}

type libraryPage struct {
	Sources []store.LibrarySource `json:"sources"`
	Groups  []store.Collection    `json:"groups"`
	Items   []store.Article       `json:"items"`
	Total   int                   `json:"total"`
	Auto    bool                  `json:"auto"`
}

func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	page, err := s.readLibrary(r.Context(), r.URL.Query(), "")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, page)
}

// The legacy catalogue and AI summarizer only see confirmed, manually
// contributed knowledge and source documents. Merge learned rules into
// the interactive view only after computing the original report identities.
func (s *Server) readLibrary(ctx context.Context, v url.Values, view string) (*libraryPage, error) {
	sources, err := s.Store.Links(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := s.Store.Collections(ctx)
	if err != nil {
		return nil, err
	}
	auto, err := s.Store.Cursor(ctx, "library", "ai")
	if err != nil {
		return nil, err
	}
	var selected map[string]bool
	if id := v.Get("source"); id != "" {
		selected = map[string]bool{}
		for _, d := range sources {
			if d.ID == id {
				if !kb.IsScope(d.Kind) {
					selected[d.Project+"\x00"+d.Link] = true
				}
				for _, m := range d.Members {
					selected[d.Project+"\x00"+m.Link] = true
				}
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(v.Get("q")))
	offset, _ := strconv.Atoi(v.Get("offset"))
	inScope := func(g *store.Collection) bool {
		if v.Get("topic") != "" {
			return g.Topic == v.Get("topic") && g.Project == v.Get("project")
		}
		return view == "" || v.Get("project_only") != "1" || g.Project == v.Get("project")
	}

	if selected == nil && q == "" && offset == 0 && view != "learned" && v.Get("conflicts") != "1" {
		reports, err := s.Store.LibraryReports(ctx)
		if err != nil {
			return nil, err
		}
		if auto == "yes" || len(reports) > 0 {
			for i := range groups {
				g := &groups[i]
				if !inScope(g) {
					continue
				}
				for _, b := range g.Batches() {
					report, ok := reports[b.ID]
					if !ok && auto != "yes" {
						continue
					}
					if !ok {
						report = store.LibraryReport{ID: b.ID, State: "queued"}
					}
					g.Reports = append(g.Reports, report)
				}
			}
		}
	}
	if view != "" {
		groups, err = s.Store.BrowseNotes(ctx, groups)
		if err != nil {
			return nil, err
		}
	}
	items := []store.Article{}
	for i := range groups {
		g := &groups[i]
		for _, a := range g.Items {
			if !inScope(g) ||
				v.Get("conflicts") == "1" && !a.Conflict || !matchArticle(a, q) {
				continue
			}
			external := a.State == "linked"
			if selected != nil || view == "linked" {
				found := false
				for _, ref := range a.Sources {
					if ref.Link != "" && (selected == nil || selected[a.Project+"\x00"+ref.Link]) {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}
			if view == "learned" && !a.Automatic || view == "saved" && (external || a.Automatic) {
				continue
			}
			items = append(items, a)
		}
		g.Items = nil
	}
	if view != "" {
		sort.Slice(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if a.Updated != b.Updated {
				return a.Updated > b.Updated
			}
			return a.ID < b.ID
		})
	}
	total := len(items)
	offset = min(total, max(0, offset))
	page := items[offset:min(total, offset+25)]
	return &libraryPage{Sources: sources, Groups: groups, Items: page, Total: total, Auto: auto == "yes"}, nil
}

func (s *Server) syncLink(ctx context.Context, d store.LibrarySource) error {
	timeout := 90 * time.Second
	if kb.IsScope(d.Kind) {
		timeout = 10 * time.Minute
	}
	child, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-child.Done():
				return
			case <-tick.C:
				if ok, err := s.Store.LinkEnabled(child, d); err == nil && !ok {
					cancel()
					return
				}
			}
		}
	}()
	var snap kb.Snapshot
	var inv kb.Inventory
	var err error
	if kb.IsScope(d.Kind) {
		inv, err = kb.Discover(child, d.Link, d.Kind)
	} else {
		snap, err = kb.Fetch(child, d.Link, d.Kind)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if child.Err() == context.Canceled {
		return nil
	}
	if child.Err() == context.DeadlineExceeded {
		err = errors.New("同步超时，请检查连接或缩小范围")
	}
	if kb.IsScope(d.Kind) {
		err = s.Store.PublishInventory(ctx, d, inv, err)
	} else {
		err = s.Store.PublishLink(ctx, d, snap, err)
	}
	if err == nil {
		s.Notify("knowledge")
	}
	return err
}

// One fetch at a time. Let a batch of links settle before scheduling summaries.
func (s *Server) libraryLoop(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var checked time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			d, err := s.Store.NextLink(ctx, now)
			if err != nil {
				slog.Warn("library sources", "err", err)
				continue
			}
			if d.ID != "" {
				if err = s.syncLink(ctx, d); err != nil {
					slog.Warn("library sync", "err", err)
				}
				continue
			}
			if now.Sub(checked) >= 20*time.Second {
				checked = now
				if err = s.Work.OrganizeLibrary(ctx); err != nil {
					slog.Warn("library organize", "err", err)
				}
			}
		}
	}
}
