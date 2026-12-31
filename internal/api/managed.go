package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/managed"
)

func (s *Server) registerManaged(mux *http.ServeMux) {
	handle := func(pattern string, fn http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !s.workOK(w) {
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r)
		})
	}
	handle("GET /api/managed", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		projects, err := s.Store.ManagedProjects(ctx)
		if err != nil {
			notFoundOr500(w, err)
			return
		}
		runs, err := s.Store.ManagedCards(ctx)
		if err != nil {
			notFoundOr500(w, err)
			return
		}
		writeJSON(w, map[string]any{"projects": projects, "runs": runs, "targets": s.Work.ManagedTargets(ctx), "as_of": time.Now().UnixMilli(), "can_manage": canManage(r), "knowledge_preview": true})
	})
	handle("GET /api/managed/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		run, err := s.Store.ManagedRun(r.Context(), r.PathValue("id"))
		if err != nil {
			notFoundOr500(w, err)
			return
		}
		writeJSON(w, run)
	})
	handle("POST /api/managed/runs/{id}/diff", workbenchManagement(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Revision int    `json:"revision"`
			Version  string `json:"version"`
		}
		if !decodeAutomation(w, r, &q) {
			return
		}
		diff, err := s.Work.ManagedDiff(r.Context(), r.PathValue("id"), q.Revision, q.Version)
		if err != nil {
			notFoundOr400(w, err)
			return
		}
		writeJSON(w, map[string]string{"diff": diff})
	}))
	handle("POST /api/managed/projects/check", workbenchManagement(func(w http.ResponseWriter, r *http.Request) {
		var p managed.Project
		if !decodeAutomation(w, r, &p) {
			return
		}
		base, err := s.Work.CheckManagedProject(r.Context(), p)
		if err != nil {
			notFoundOr400(w, err)
			return
		}
		writeJSON(w, map[string]string{"base": base})
	}))
	handle("POST /api/managed/projects", workbenchManagement(func(w http.ResponseWriter, r *http.Request) {
		var p managed.Project
		if !decodeAutomation(w, r, &p) {
			return
		}
		saved, err := s.Work.SaveManagedProjectOnce(r.Context(), p, r.Header.Get("Idempotency-Key"))
		if err != nil {
			notFoundOr400(w, err)
			return
		}
		writeJSON(w, saved)
	}))
	handle("POST /api/managed/preview", workbenchManagement(func(w http.ResponseWriter, r *http.Request) {
		var q work.ManagedBatch
		if !decodeAutomation(w, r, &q) {
			return
		}
		v, err := s.Work.PreviewManaged(r.Context(), q)
		if err != nil {
			notFoundOr400(w, err)
			return
		}
		writeJSON(w, v)
	}))
	handle("POST /api/managed/runs", workbenchManagement(func(w http.ResponseWriter, r *http.Request) {
		var q work.ManagedBatch
		if !decodeAutomation(w, r, &q) {
			return
		}
		runs, err := s.Work.StartManaged(r.Context(), q, r.Header.Get("Idempotency-Key"))
		if errors.Is(err, managed.ErrKnowledgeChanged) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			writeJSON(w, map[string]any{"error": err.Error(), "repreview": true})
			return
		}
		if err != nil {
			notFoundOr400(w, err)
			return
		}
		writeJSON(w, runs)
	}))
	handle("POST /api/managed/runs/{id}", workbenchManagement(func(w http.ResponseWriter, r *http.Request) {
		var q managed.Command
		if !decodeAutomation(w, r, &q) {
			return
		}
		run, err := s.Work.ManagedAction(r.Context(), r.PathValue("id"), q)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, run)
	}))
}
