package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/yintamaa/life-agent/pkg/memory"
)

// This view is read on demand. Keep the pause boundary, exclusions and
// evidence in a single snapshot. Never persist another copy of input text.
func (s *Store) RecentInterests(ctx context.Context, now time.Time) (memory.Interests, error) {
	var counter memory.InterestCounter
	empty := counter.Summary(nil)
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	on, since, err := learningWindow(ctx, tx)
	if err != nil || !on {
		return empty, err
	}
	hidden := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT substr(key,10) FROM cursors WHERE source='knowledge' AND key LIKE 'interest/%' AND value='no'`)
	if err != nil {
		return empty, err
	}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return empty, err
		}
		hidden[key] = true
	}
	if err := rows.Close(); err != nil {
		return empty, err
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}

	// Include the dialogue partial index predicate so SQLite can bound the
	// scan by date even on a long-lived Hub. Keep only direct, ordinary chats.
	since = max(since, now.AddDate(0, 0, -7).UnixMilli())
	rows, err = tx.QueryContext(ctx, `SELECT e.task_id,e.seq,e.at,json_extract(e.payload,'$.text')
 FROM task_events e JOIN tasks t ON t.id=e.task_id
 WHERE e.type IN ('user','text','result','error') AND e.type='user' AND e.at>? AND e.at<=?
 AND t.automatic=0 AND t.team='' AND t.parent_id='' AND t.conversation_id=''
 AND json_valid(e.payload) AND json_type(e.payload,'$.text')='text'
 AND length(json_extract(e.payload,'$.text')) BETWEEN 1 AND 300
 AND coalesce(json_extract(e.payload,'$.mode'),'') IN ('','steer')
 AND json_extract(e.payload,'$.memory') IS NULL
 ORDER BY e.at DESC,e.task_id DESC,e.seq DESC LIMIT 500`, since, now.UnixMilli())
	if err != nil {
		return empty, err
	}
	defer rows.Close()
	for rows.Next() {
		var e memory.Occurrence
		var text string
		if err := rows.Scan(&e.Task, &e.Seq, &e.At, &text); err != nil {
			return empty, err
		}
		counter.Observe(e, text)
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}
	return counter.Summary(hidden), nil
}
