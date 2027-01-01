package managed

import (
	"strings"
	"testing"
)

func TestReviewSessionIsolation(t *testing.T) {
	r := reviewed(t)
	result(&r, compatibilityReview)
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
	ids := map[string]SessionIdentity{}
	for _, s := range r.Steps {
		if s.Agent() && s.Task != "" {
			ids[s.Task] = SessionIdentity{Node: r.Project.Node, Runtime: s.Runtime, ID: "private-" + s.Task, ReadOnly: s.Kind == Review || s.Kind == Plan}
		}
	}
	check := func(want bool) {
		t.Helper()
		if err := r.CheckReviewSessions(ids); (err == nil) != want || err != nil && strings.Contains(err.Error(), "private-") {
			t.Fatalf("want %v, got %v", want, err)
		}
	}
	check(true)
	last := r.Previous(Review)
	normal := ids[last.Task]
	for _, s := range r.Steps {
		if !s.Agent() || s.Task == last.Task {
			continue
		}
		// Same native session, even if only one of the turns was read-only.
		orig := ids[s.Task]
		same := normal
		same.ReadOnly = orig.ReadOnly
		ids[s.Task] = same
		check(false)
		same.Runtime = "another-runtime"
		ids[s.Task] = same
		check(s.Kind != Review)
		ids[s.Task] = orig
	}
	for _, alter := range []func(*SessionIdentity){
		func(v *SessionIdentity) { v.ID = " " },
		func(v *SessionIdentity) { v.ReadOnly = false },
		func(v *SessionIdentity) { v.Node = "another-node" },
		func(v *SessionIdentity) { v.Runtime = "another-runtime" },
	} {
		v := normal
		alter(&v)
		ids[last.Task] = v
		check(false)
	}
	delete(ids, last.Task)
	check(false)
	ids[last.Task] = normal
	check(true)
	// The current round must not reuse an older failed reviewer, but
	// correcting the retry must not require erasing the failed record.
	stale := Step{Kind: Review, State: "failed", Task: "from-older-round"}
	r.Steps = append([]Step{stale}, r.Steps...)
	r.Current++
	ids[stale.Task] = normal
	check(false)
	ids[stale.Task] = SessionIdentity{Node: normal.Node, Runtime: normal.Runtime, ID: "private-old"}
	check(true)
}
