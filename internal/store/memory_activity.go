package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/yintamaa/life-agent/pkg/dialog"
	"github.com/yintamaa/life-agent/pkg/memory"
)

func personalPreference(k Knowledge) bool {
	return k.State == "active" && k.Kind == "偏好" && k.Project == ""
}

// MemoryActivity describes prepared inputs only. A response may have failed,
// been stopped early or simply ignored a suggestion.
type MemoryActivity struct {
	Updated int64  `json:"updated"`
	Count   int    `json:"count"`
	Task    string `json:"task"`
	At      int64  `json:"at"`
	Reply   int64  `json:"reply,omitempty"`
	Reason  string `json:"reason,omitempty"`
	replyAt int64  // Used only to rule out answers arriving after a review.
}

// Read receipts only when the user opens the library. No second copy of the
// conversation or long-lived counter survives removal or a change of revision.
func (s *Store) RecentMemory(ctx context.Context, items []Knowledge, now time.Time) (map[string]MemoryActivity, error) {
	versions := make(map[string]int64, len(items))
	for _, k := range items {
		if k.State == "active" {
			versions[k.ID] = k.Updated
		}
	}
	activity := make(map[string]MemoryActivity)
	if len(versions) == 0 {
		return activity, nil
	}
	// Only the next unambiguous result can be this delivery's answer. If
	// another input arrives first, fall back to opening the conversation.
	// Only read enough of an answer to reject empty/control-only results.
	rows, err := s.db.QueryContext(ctx, `SELECT m.task_id,m.at,m.payload,coalesce(r.seq,0),coalesce(r.at,0),
 CASE WHEN json_valid(r.payload) THEN
   CASE WHEN json_type(r.payload,'$.text')='text' AND coalesce(json_extract(r.payload,'$.is_error'),0)=0
        THEN substr(json_extract(r.payload,'$.text'),1,128) ELSE '' END
 ELSE '' END
 FROM task_events m
 LEFT JOIN task_events r ON r.task_id=m.task_id AND r.type='result' AND r.at<=? AND r.seq=(
   SELECT e.seq FROM task_events e WHERE e.task_id=m.task_id AND e.seq>m.seq
     AND e.type IN ('user','result','error','memory_context','cancelled') ORDER BY e.seq LIMIT 1)
 WHERE m.type='memory_context' AND m.at>? AND m.at<=? ORDER BY m.at DESC,m.task_id DESC,m.seq DESC`,
		now.UnixMilli(), now.AddDate(0, 0, -7).UnixMilli(), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var event struct {
			Included []memory.Reference `json:"included"`
		}
		var task, preview string
		var at, reply, replyAt int64
		var payload []byte
		if err := rows.Scan(&task, &at, &payload, &reply, &replyAt, &preview); err != nil {
			return nil, err
		}
		if json.Unmarshal(payload, &event) != nil {
			continue
		}
		seen := make(map[string]bool)
		for _, ref := range event.Included {
			if ref.Reason == "review" || ref.Updated == 0 || versions[ref.ID] != ref.Updated || seen[ref.ID] {
				continue
			}
			seen[ref.ID] = true
			stat := activity[ref.ID]
			if stat.Count == 0 {
				stat = MemoryActivity{Updated: ref.Updated, Task: task, At: at, Reason: ref.Reason}
				if dialog.Visible(preview) != "" {
					stat.Reply = reply
					stat.replyAt = replyAt
				}
			}
			stat.Count++
			activity[ref.ID] = stat
		}
	}
	return activity, rows.Err()
}

// PersonalReview prepares a compact, read-only answer to a question about
// the user's own habits. Only this path consults recent receipts at turn time.
func (s *Store) PersonalReview(ctx context.Context, now time.Time, budget int) (memory.Context, error) {
	items, err := s.ListKnowledge(ctx, KnowledgeFilter{State: "active", PersonalPreferences: true})
	if err != nil {
		return memory.Context{}, err
	}
	total := len(items)
	if total == knowledgePageSize {
		total, err = s.PersonalPreferenceCount(ctx)
		if err != nil {
			return memory.Context{}, err
		}
	}
	stats, err := s.RecentMemory(ctx, items, now)
	if err != nil {
		return memory.Context{}, err
	}
	evidence := make([]memory.ReviewItem, 0, len(items))
	for _, item := range items {
		stat := stats[item.ID]
		evidence = append(evidence, memory.ReviewItem{Knowledge: item, Delivered: stat.Count, HasAnswer: stat.Reply > 0})
	}
	return memory.PersonalReview(evidence, total, budget), nil
}
