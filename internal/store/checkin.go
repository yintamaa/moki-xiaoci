package store

import (
	"context"
	"time"

	"github.com/yintamaa/life-agent/pkg/priority"
)

// CheckIn scopes the agenda to the same open rows as Today. WorkCounts also
// includes idle and failed sessions, so never use its total as a running count.
func (s *Store) CheckIn(ctx context.Context, now time.Time, questions int, decisionsOnly bool) (priority.CheckIn, error) {
	var c priority.CheckIn
	c.Questions = questions
	c.DecisionsOnly = decisionsOnly
	err := s.db.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM approvals WHERE status='pending' AND expires_at>?),
 (SELECT count(*) FROM notes WHERE state=?),
 (SELECT count(*) FROM notes WHERE state IN (?,?)),
 (SELECT count(*) FROM tasks t WHERE status IN ('running','queued') AND NOT `+automaticSessionSQL+`
 AND COALESCE(json_extract(NULLIF(t.team,''),'$.role'),'')<>'main'),
 (SELECT count(*) FROM tasks t WHERE status NOT IN ('done','cancelled','failed')
 AND json_extract(NULLIF(t.team,''),'$.role')='lead'
 AND json_extract(t.team,'$.phase')='plan_ready'),
 (SELECT count(*) FROM workflow_runs WHERE state IN ('waiting','draft','uncertain'))`,
		ms(now), NoteNeedsUser, NoteRunning, NoteReview).Scan(&c.Approvals, &c.Decisions, &c.Delegated, &c.Running, &c.Plans, &c.Workflows)
	if err != nil {
		return priority.CheckIn{}, err
	}
	rows, err := s.Today(ctx, now)
	if err != nil {
		return priority.CheckIn{}, err
	}
	items := make([]priority.AgendaItem, 0, len(rows))
	for _, r := range rows {
		if r.State != "open" || r.Reason == "对方已撤销" {
			continue
		}
		items = append(items, priority.AgendaItem{
			Ref:  priority.Ref{ID: r.ID, Revision: r.Revision, Personal: r.Personal},
			Item: r.Item, Handoff: r.Handoff,
		})
	}
	return c.Prioritize(now, items), nil
}
