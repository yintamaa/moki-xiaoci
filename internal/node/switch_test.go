package node

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestPauseForHubChange(t *testing.T) {
	n := &Node{sessions: map[string]*session{"running": {}}, pending: map[string]chan hookResponse{"approval": make(chan hookResponse)}}
	commits := 0
	commit := func() error { commits++; return nil }
	blocked := func() {
		t.Helper()
		if n.PauseForHubChange(commit) == nil || n.paused || commits != 0 {
			t.Fatal("busy switch committed or interrupted original work")
		}
	}
	blocked()
	delete(n.sessions, "running")
	blocked()
	delete(n.pending, "approval")
	n.outside.acting.Lock()
	blocked()
	n.outside.acting.Unlock()
	n.outside.rejoining = 1
	blocked()
	n.outside.rejoining = 0
	failure := errors.New("write failed")
	if err := n.PauseForHubChange(func() error { return failure }); !errors.Is(err, failure) || n.paused {
		t.Fatal("failed write interrupted original node")
	}
	if err := n.PauseForHubChange(commit); err != nil || !n.paused || commits != 1 {
		t.Fatal(err, commits, n.paused)
	}
	n.ResumeLocal()
	if n.paused {
		t.Fatal("could not restore local node")
	}
}

func TestRetireKeepsClientUntilCommit(t *testing.T) {
	c := &Client{node: &Node{}}
	c.gate.RLock()
	if c.Retire(func() error { t.Fatal("race with in-flight RPC"); return nil }) == nil {
		t.Fatal("retired busy client")
	}
	c.gate.RUnlock()
	if c.Retire(func() error { return errors.New("write failed") }) == nil || c.retired || c.node.paused {
		t.Fatal("original client lost")
	}
	if err := c.Retire(func() error { return nil }); err != nil || !c.retired || !c.node.paused {
		t.Fatal("failed to retire old client", err)
	}
}

func TestJoinWaitsForInitialQuotaOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, active := range []bool{false, true} {
			c := &Client{node: &Node{}}
			if active {
				c.node.sessions = map[string]*session{"unfinished": {}}
			}
			for _, delay := range []time.Duration{time.Second, 2 * time.Second} {
				c.startQuotaRequest()
				c.gate.RLock()
				go func() {
					time.Sleep(delay)
					c.gate.RUnlock()
					c.finishQuotaRequest()
				}()
			}
			committed := false
			now := time.Now()
			err := c.Retire(func() error { committed = true; return nil })
			if time.Since(now) != 2*time.Second || committed == active || c.retired == active || (err != nil) != active {
				t.Fatalf("active work %v, got commit=%v retired=%v wait=%v error=%v", active, committed, c.retired, time.Since(now), err)
			}
		}
	})
}

func TestJoinRechecksGateAfterQuotaAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Client{node: &Node{}}
		c.startQuotaRequest()
		c.gate.RLock()
		commit := func() error { t.Fatal("retired during in-flight RPC"); return nil }
		now := time.Now()
		if c.Retire(commit) == nil || time.Since(now) != 6*time.Second || c.retired {
			t.Fatal("quota timeout did not leave the node attached")
		}
		c.gate.RLock() // new work arrived before the read finished
		go func() {
			time.Sleep(time.Second)
			c.gate.RUnlock()
			c.finishQuotaRequest()
		}()
		if c.Retire(commit) == nil || c.retired {
			t.Fatal("accepted while another request was running")
		}
		c.gate.RUnlock()
		if err := c.Retire(func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	})
}
