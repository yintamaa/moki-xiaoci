package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/yintamaa/life-agent/pkg/workspace"
)

const automaticSessionSQL = `(t.automatic=1 OR t.parent_id<>'' OR
 COALESCE(json_extract(NULLIF(t.team,''),'$.role'),'') IN ('sub','note'))`

type SessionChild struct {
	ID               string              `json:"id"`
	Title            string              `json:"title"`
	Status           string              `json:"status"`
	Node             string              `json:"node"`
	Workspace        string              `json:"workspace"`
	WorkspaceTarget  *workspace.Location `json:"workspace_target,omitempty"`
	Runtime          string              `json:"runtime"`
	SessionID        string              `json:"session_id"`
	UpdatedAt        time.Time           `json:"updated_at"`
	PendingApprovals int                 `json:"pending_approvals"`
}

type SessionTask struct {
	Task
	Children []SessionChild `json:"children,omitempty"`
}

func (s *Store) SessionTasks(ctx context.Context, tasks []Task) ([]SessionTask, error) {
	return sessionTasks(ctx, s.db, tasks, time.Now().UnixMilli())
}

func sessionTasks(ctx context.Context, db recordReader, tasks []Task, now int64) ([]SessionTask, error) {
	result := make([]SessionTask, len(tasks))
	parents := make(map[string]int)
	var ids []string
	for index, task := range tasks {
		result[index].Task = task
		if task.Team == nil || task.Team.Role != TeamMain {
			parents[task.ID] = index
			ids = append(ids, task.ID)
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT t.parent_id,t.id,t.title,t.status,t.node,t.workspace,t.workspace_target,t.runtime,
 t.session_id,t.updated_at,(SELECT COUNT(*) FROM approvals a WHERE a.task_id=t.id AND a.status='pending' AND a.expires_at>?)
 FROM tasks t WHERE t.parent_id!='' AND t.parent_id IN (SELECT value FROM json_each(?)) ORDER BY t.updated_at DESC,t.id`, now, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var child SessionChild
		var parent, target string
		var updated int64
		if err := rows.Scan(&parent, &child.ID, &child.Title, &child.Status, &child.Node, &child.Workspace, &target, &child.Runtime,
			&child.SessionID, &updated, &child.PendingApprovals); err != nil {
			return nil, err
		}
		child.UpdatedAt = fromMS(updated)
		if target != "" {
			if err := json.Unmarshal([]byte(target), &child.WorkspaceTarget); err != nil {
				return nil, err
			}
		}
		index := parents[parent]
		result[index].Children = append(result[index].Children, child)
	}
	return result, rows.Err()
}

// Only promote historical rows with a recorded trigger. A title, auto_start
// or a team role alone says nothing about who submitted a task.
func (s *Store) migrateTaskOrigin() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var present bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('tasks') WHERE name='automatic')").Scan(&present); err != nil {
		return err
	}
	if present {
		return nil
	}
	_, err = tx.Exec(`
 ALTER TABLE tasks ADD COLUMN automatic INTEGER NOT NULL DEFAULT 0;
 WITH RECURSIVE triggered(id) AS (
   SELECT body FROM client_ops WHERE key GLOB 'task|ux-*-*' AND status=201
   UNION
   SELECT j.value FROM workflow_runs w, json_tree(w.data,'$.steps') j
   WHERE j.key='task_id' AND (json_extract(w.data,'$.trigger') IS NOT NULL OR json_extract(w.data,'$.scheduled_at') IS NOT NULL)
   UNION
   SELECT t.id FROM tasks t JOIN triggered p ON t.parent_id=p.id WHERE p.id!=''
 )
 UPDATE tasks SET automatic=1 WHERE id IN (SELECT id FROM triggered);
 `)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Keep existing aggregate counts available to older clients.
func (s *Store) AutomaticCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM tasks t WHERE `+automaticSessionSQL+` AND status NOT IN ('done','cancelled') AND team NOT LIKE '%"role":"main"%'`).Scan(&n)
	return n, err
}

// TaskSummary is the list projection. Do not embed Task: new detail fields,
// pending inputs and team plans must not be sent to every open tab.
type TaskSummary struct {
	SessionChild
	Automatic      bool           `json:"automatic,omitempty"`
	Agent          string         `json:"agent,omitempty"`
	Model          string         `json:"model"`
	Effort         string         `json:"effort,omitempty"`
	ConversationID string         `json:"conversation_id"`
	Workdir        string         `json:"workdir"`
	Preview        string         `json:"result_preview,omitempty"`
	Error          string         `json:"error"`
	CostUSD        float64        `json:"cost_usd"`
	CreatedAt      time.Time      `json:"created_at"`
	ParentID       string         `json:"parent_id,omitempty"`
	Team           *TeamSummary   `json:"team,omitempty"`
	Activity       string         `json:"activity,omitempty"`
	ActivityAt     *time.Time     `json:"activity_at,omitempty"`
	TurnAt         *time.Time     `json:"turn_at,omitempty"`
	Children       []SessionChild `json:"children,omitempty"`
}

type TeamSummary struct {
	Role    string `json:"role"`
	Phase   string `json:"phase,omitempty"`
	Round   int    `json:"round,omitempty"`
	Retired bool   `json:"retired,omitempty"`
}

// TaskFeed keeps manual and automatic limits separate and includes approvals
// outside both windows. Read all origins and children at one point in time.
func (s *Store) TaskFeed(ctx context.Context) ([]TaskSummary, error) {
	const limit = 100
	// SQLite substr counts characters, not UTF-8 bytes. Neither instruction
	// nor the full result has to cross the database boundary.
	const fields = taskIdentity + `'', ` + taskLocation +
		`CASE WHEN t.status='idle' THEN substr(t.result,1,160) ELSE '' END, substr(t.error,1,240), ` + taskActivity
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	var tasks []Task
	seen := make(map[string]bool)
	capped := false
	for _, origin := range []string{"manual", "automatic", "approvals"} {
		if origin == "approvals" && !capped {
			break
		}
		rows, err := tasksByOrigin(ctx, tx, "active", limit, origin, fields, now)
		if err != nil {
			return nil, err
		}
		capped = capped || len(rows) == limit
		for _, t := range rows {
			if !seen[t.ID] {
				seen[t.ID] = true
				tasks = append(tasks, t)
			}
		}
	}
	sessions, err := sessionTasks(ctx, tx, tasks, now)
	if err != nil {
		return nil, err
	}
	out := make([]TaskSummary, len(sessions))
	for i, t := range sessions {
		out[i] = TaskSummary{
			SessionChild: SessionChild{ID: t.ID, Title: t.Title, Status: t.Status, Node: t.Node, Workspace: t.Workspace, WorkspaceTarget: t.WorkspaceTarget, Runtime: t.Runtime, SessionID: t.SessionID, UpdatedAt: t.UpdatedAt, PendingApprovals: t.PendingApprovals},
			Automatic:    t.Automatic, Agent: t.Agent, Model: t.Model, Effort: t.Effort, ConversationID: t.ConversationID, Workdir: t.Workdir,
			Preview: t.Result, Error: t.Error, CostUSD: t.CostUSD, CreatedAt: t.CreatedAt, ParentID: t.ParentID,
			Activity: t.Activity, ActivityAt: t.ActivityAt, TurnAt: t.TurnAt, Children: t.Children,
		}
		if g := t.Team; g != nil {
			out[i].Team = &TeamSummary{Role: g.Role, Phase: g.Phase, Round: g.Round, Retired: g.Retired}
		}
	}
	return out, nil
}
