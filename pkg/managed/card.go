package managed

// Card is a projection of a single demand, not a counter of tasks or attempts.
// The board can render and filter history without downloading prompts or logs.
type Card struct {
	ID             string `json:"id"`
	Revision       int    `json:"revision"`
	ProjectID      string `json:"project_id"`
	ProjectName    string `json:"project_name"`
	Title          string `json:"title"`
	State          string `json:"state"`
	Created        int64  `json:"created"`
	Updated        int64  `json:"updated"`
	ReadyAt        int64  `json:"ready_at,omitempty"`
	AcceptedAt     int64  `json:"accepted_at,omitempty"`
	Current        string `json:"current,omitempty"`
	Following      string `json:"following,omitempty"`
	Waiting        string `json:"waiting,omitempty"`
	Problem        string `json:"problem,omitempty"`
	NeedsApproval  bool   `json:"needs_approval,omitempty"`
	AgentDone      bool   `json:"agent_done,omitempty"`
	Reviewed       bool   `json:"reviewed,omitempty"`
	Repairs        int    `json:"repairs"`
	Returns        int    `json:"returns"`
	Interventions  int    `json:"interventions"`
	Approvals      int    `json:"approvals"`
	Series         string `json:"series,omitempty"`
	Superseded     string `json:"superseded,omitempty"`
	NextAt         int64  `json:"next_at,omitempty"`
	SchedulePaused bool   `json:"schedule_paused,omitempty"`
}

func (r *Run) Card() Card {
	c := Card{ID: r.ID, Revision: r.Revision, ProjectID: r.Project.ID, ProjectName: r.Project.Name, Title: r.Title, State: r.State, Created: r.Created, Updated: r.Updated, ReadyAt: r.ReadyAt, AcceptedAt: r.AcceptedAt,
		Waiting: r.Waiting, Problem: r.Problem, NeedsApproval: r.NeedsApproval,
		Repairs: r.Repairs, Returns: r.Returns, Interventions: r.Interventions, Approvals: r.Approvals,
		Series: r.Series, Superseded: r.Superseded, NextAt: r.NextAt, SchedulePaused: r.SchedulePaused}
	if s := r.Step(); s != nil {
		c.Current = s.Title
		if r.Current+1 < len(r.Steps) {
			c.Following = r.Steps[r.Current+1].Title
		}
	}
	if s := r.Previous(Execute); s != nil && s.State == "passed" {
		c.AgentDone = r.Step() == nil || r.Step().Kind != Execute
	}
	c.Reviewed = (r.State == Ready || r.State == Accepted) && r.ReadyAt > 0
	return c
}

// Due returns zero if a user decision is required. A timed-out active task
// must still be reconciled even when a provider's next poll would be later.
func (r *Run) Due() int64 {
	if r.CancelTask != "" {
		return 1
	}
	if r.State == Paused && r.Step() != nil && r.Step().State == Running && r.Step().Task != "" {
		return 1
	}
	if r.State == Running {
		if s := r.Step(); s != nil && s.Next > 0 {
			return min(s.Next, r.Deadline)
		}
		return 1
	}
	if r.State == Accepted && !r.SchedulePaused && r.Superseded == "" {
		return r.NextAt
	}
	return 0
}
