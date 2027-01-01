package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/memory"
)

// Keep managed runs separate from legacy workflow_runs. An older Hub can
// read its own workflows after a rollback without advancing unfamiliar steps.
const managedSchema = `
CREATE TABLE IF NOT EXISTS managed_projects (
 id TEXT PRIMARY KEY, revision INTEGER NOT NULL, data TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS managed_runs (
 id TEXT PRIMARY KEY, revision INTEGER NOT NULL, updated INTEGER NOT NULL,
 due INTEGER NOT NULL, request_key TEXT NOT NULL, request_hash TEXT NOT NULL,
 card TEXT NOT NULL, data TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS managed_due ON managed_runs(due) WHERE due>0;
CREATE INDEX IF NOT EXISTS managed_request ON managed_runs(request_key);
CREATE INDEX IF NOT EXISTS managed_attention ON managed_runs(id) WHERE json_extract(card,'$.state') IN ('ready','blocked') OR json_extract(card,'$.needs_approval')=1;
CREATE INDEX IF NOT EXISTS managed_order ON managed_runs(updated DESC);
`

var ErrManagedConflict = errors.New("项目或作业已变化，请刷新后核对")

func (s *Store) ManagedKnowledge(ctx context.Context, p managed.Project, d managed.Demand) ([]managed.Reference, error) {
	return managedKnowledge(ctx, s.db, p, d)
}

func managedKnowledge(ctx context.Context, db recordReader, p managed.Project, d managed.Demand) ([]managed.Reference, error) {
	ws := memory.NewWorkspace(p.Node, p.Workspace, filepath.Clean(p.Path))
	plan := memory.ProjectPlan(ws, d.Title, d.Goal, d.Criteria)
	text := strings.Join([]string{d.Title, d.Goal, d.Criteria}, "\n")
	hits, err := knowledgeHits(ctx, db, text, plan, true)
	if err == nil && len(hits) == 0 && p.Mode == managed.Git {
		if fallback, ok := plan.PathHistory(text); ok {
			plan = fallback
			hits, err = knowledgeHits(ctx, db, text, plan, true)
		}
	}
	if err != nil {
		return nil, err
	}
	var candidates []managed.Reference
	for _, h := range plan.ProjectHits(hits) {
		item := managed.Reference{ID: h.ID, Updated: h.Updated, Origin: "saved", Title: h.Title, Source: h.Source, Text: plan.Passage(h)}
		item.DevelopmentOnly = p.Mode == managed.Git && (h.Kind == "经验" || h.Kind == "研发经验")
		if h.Binding != "" {
			// A workspace rule may contain a private task ID in its provenance.
			item.Origin, item.Source = "workspace", "项目约定"
			if !h.Relevant {
				item.Source = "工作区通用约定"
			} else if h.Kind == "经验" {
				item.Source = "项目经验"
			}
		} else if h.State == "linked" {
			item.Origin = "linked"
		}
		candidates = append(candidates, item)
	}
	return p.References(candidates), nil
}

func (s *Store) ManagedProjects(ctx context.Context) ([]managed.Project, error) {
	return listRecords[managed.Project](ctx, s.db, "SELECT data FROM managed_projects ORDER BY rowid DESC")
}
func (s *Store) ManagedProject(ctx context.Context, id string) (managed.Project, error) {
	return readRecord[managed.Project](s.db.QueryRowContext(ctx, "SELECT data FROM managed_projects WHERE id=?", id))
}
func oneManaged(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrManagedConflict
	}
	return nil
}
func (s *Store) SaveManagedProject(ctx context.Context, p *managed.Project) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	next := *p
	next.Revision++
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if p.Revision == 0 {
		err = oneManaged(s.db.ExecContext(ctx, "INSERT INTO managed_projects(id,revision,data) VALUES(?,?,?) ON CONFLICT DO NOTHING", next.ID, next.Revision, string(raw)))
	} else {
		err = oneManaged(s.db.ExecContext(ctx, "UPDATE managed_projects SET revision=?,data=? WHERE id=? AND revision=?", next.Revision, string(raw), p.ID, p.Revision))
	}
	if err == nil {
		*p = next
		s.changed("workflows")
	}
	return err
}
func (s *Store) ManagedCards(ctx context.Context) ([]managed.Card, error) {
	return listRecords[managed.Card](ctx, s.db, "SELECT card FROM managed_runs ORDER BY updated DESC,rowid DESC")
}
func (s *Store) ManagedRun(ctx context.Context, id string) (managed.Run, error) {
	return readRecord[managed.Run](s.db.QueryRowContext(ctx, "SELECT data FROM managed_runs WHERE id=?", id))
}
func (s *Store) DueManaged(ctx context.Context, now time.Time) ([]managed.Run, error) {
	return listRecords[managed.Run](ctx, s.db, "SELECT data FROM managed_runs WHERE due>0 AND due<=? ORDER BY updated", now.UnixMilli())
}
func saveManaged(ctx context.Context, ex execer, r *managed.Run, key, hash string) error {
	next := *r
	next.Revision++
	next.Updated = time.Now().UnixMilli()
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	card, err := json.Marshal(next.Card())
	if err != nil {
		return err
	}
	if r.Revision == 0 {
		err = oneManaged(ex.ExecContext(ctx, "INSERT INTO managed_runs(id,revision,updated,due,request_key,request_hash,card,data) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", r.ID, next.Revision, next.Updated, next.Due(), key, hash, string(card), string(data)))
	} else {
		err = oneManaged(ex.ExecContext(ctx, "UPDATE managed_runs SET revision=?,updated=?,due=?,card=?,data=? WHERE id=? AND revision=?", next.Revision, next.Updated, next.Due(), string(card), string(data), r.ID, r.Revision))
	}
	if err == nil {
		*r = next
	}
	return err
}
func (s *Store) SaveManaged(ctx context.Context, r *managed.Run) error {
	if r.Revision < 1 {
		return ErrManagedConflict
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	err := saveManaged(ctx, s.db, r, "", "")
	if err == nil {
		s.changed("workflows")
	}
	return err
}

func managedReplay(ctx context.Context, db recordReader, key, hash string) ([]managed.Card, error) {
	var seen string
	err := db.QueryRowContext(ctx, "SELECT request_hash FROM managed_runs WHERE request_key=? LIMIT 1", key).Scan(&seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if seen != hash {
		return nil, errors.New("同一提交编号的需求已变化，请核对原作业")
	}
	return listRecords[managed.Card](ctx, db, "SELECT card FROM managed_runs WHERE request_key=? ORDER BY rowid", key)
}

func (s *Store) ManagedReplay(ctx context.Context, key, hash string) ([]managed.Card, error) {
	return managedReplay(ctx, s.db, key, hash)
}

// A batch either starts in full against the previewed project revision, or
// starts nothing. A scheduled successor and the old owner's retirement are
// committed together, so neither an HTTP retry nor a restart can fork a run.
func (s *Store) StartManaged(ctx context.Context, key, hash string, runs []managed.Run, old *managed.Run) ([]managed.Card, error) {
	if len(runs) == 0 || key == "" || hash == "" {
		return nil, ErrManagedConflict
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if existing, err := managedReplay(ctx, tx, key, hash); err != nil || existing != nil {
		return existing, err
	}
	p, err := readRecord[managed.Project](tx.QueryRowContext(ctx, "SELECT data FROM managed_projects WHERE id=?", runs[0].Project.ID))
	if err != nil {
		return nil, err
	}
	if p.Archived {
		return nil, ErrManagedConflict
	}
	if old != nil {
		if len(runs) != 1 || old.State != managed.Accepted || old.Superseded != "" || old.SchedulePaused || old.Series == "" || runs[0].Series != old.Series || old.Project != p {
			return nil, ErrManagedConflict
		}
		prior := *old
		prior.Superseded, prior.NextAt = runs[0].ID, 0
		if err = saveManaged(ctx, tx, &prior, "", ""); err != nil {
			return nil, err
		}
	}
	cards := make([]managed.Card, 0, len(runs))
	for i := range runs {
		r := &runs[i]
		if r.Project != p || r.Revision != 0 {
			return nil, ErrManagedConflict
		}
		// Close the gap between preview and commit. A repeat may reuse only
		// the previously confirmed excerpts, never newly discovered notes.
		if len(r.Knowledge) > 0 {
			current, err := managedKnowledge(ctx, tx, p, r.Demand)
			if err != nil {
				return nil, err
			}
			for _, ref := range r.Knowledge {
				if !slices.Contains(current, ref) {
					return nil, managed.ErrKnowledgeChanged
				}
			}
		}
		if err = saveManaged(ctx, tx, r, key, hash); err != nil {
			return nil, err
		}
		cards = append(cards, r.Card())
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.changed("workflows")
	return cards, nil
}

// Counts include all prompts, not only the ones the user approved. A denied
// or expired request cannot be laundered into a passing model response.
func (s *Store) ManagedApprovals(ctx context.Context, id string) (count int, pending, denied bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE status='pending')>0,count(*) FILTER(WHERE status IN ('denied','expired'))>0 FROM approvals WHERE task_id=?`, id).Scan(&count, &pending, &denied)
	return
}

// Only actual decisions belong on the workbench badge. Offline executors
// and pending platform checks do not require a user intervention.
func (s *Store) WaitingManaged(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM managed_runs WHERE
 json_extract(card,'$.state') IN ('ready','blocked') OR json_extract(card,'$.needs_approval')=1`).Scan(&n)
	return n, err
}

// CheckManagedReviews reads only session identities and the dispatcher's
// read-only reservations, together in a single snapshot.
func (s *Store) CheckManagedReviews(ctx context.Context, r *managed.Run) error {
	var ids []string
	for _, step := range r.Steps {
		if step.Agent() && step.Task != "" {
			ids = append(ids, step.Task)
		}
	}
	keys, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,t.node,t.runtime,t.session_id,
  EXISTS(SELECT 1 FROM dev_readonly_tasks ro WHERE ro.id=t.id)
  FROM tasks t WHERE t.id IN (SELECT value FROM json_each(?))`, string(keys))
	if err != nil {
		return err
	}
	defer rows.Close()
	sessions := make(map[string]managed.SessionIdentity, len(ids))
	for rows.Next() {
		var id string
		var v managed.SessionIdentity
		if err := rows.Scan(&id, &v.Node, &v.Runtime, &v.ID, &v.ReadOnly); err != nil {
			return err
		}
		sessions[id] = v
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return r.CheckReviewSessions(sessions)
}
