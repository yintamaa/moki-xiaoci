package autoreply

import (
	"errors"
	"strings"
	"time"
)

const (
	Queued     = "queued"
	Observed   = "observed"
	Pending    = "pending"
	Skipped    = "skipped"
	Superseded = "superseded"
	Failed     = "failed"
	Sending    = "sending"
	Unknown    = "unknown"
	Sent       = "sent"
	Dismissed  = "dismissed"
)

var ErrChanged = errors.New("消息或托管设置已变化，请刷新后核对")
var ErrUncertain = errors.New("请先在飞书核对上次发送结果")

type Turn struct {
	ID        string `json:"id"`
	At        int64  `json:"at"`
	Incoming  string `json:"incoming"`
	Status    string `json:"status"`
	Draft     string `json:"draft,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Actual    string `json:"actual,omitempty"`
	Ambiguous bool   `json:"ambiguous,omitempty"`
	Replay    bool   `json:"replay,omitempty"`
	Automatic bool   `json:"automatic,omitempty"`
	SentAt    int64  `json:"sent_at,omitempty"`
	Reference string `json:"reference,omitempty"`
}
type State struct {
	Revision     int64  `json:"revision"`
	Mode         string `json:"mode"`
	Tone         string `json:"tone"`
	Since        int64  `json:"since"`
	ForgetBefore int64  `json:"forget_before"`
	Habits       Habits `json:"habits"`
	Current      *Turn  `json:"current,omitempty"`
	Recent       []Turn `json:"recent,omitempty"`
}

func (s *State) archive() {
	if t := s.Current; t != nil {
		if t.Status == Pending || t.Status == Queued || t.Status == Failed {
			t.Status = Superseded
		}
		s.Recent = append([]Turn{*t}, s.Recent[:min(5, len(s.Recent))]...)
		s.Current = nil
	}
}

func (s *State) Unresolved() bool {
	return s.Current != nil && (s.Current.Status == Sending || s.Current.Status == Unknown)
}

func (s *State) Configure(mode, tone string, confirmed bool, now time.Time) error {
	tone = strings.TrimSpace(tone)
	if !ValidMode(mode) || mode == Auto && !confirmed || tone != "" && !ValidText(tone, 240) {
		return errors.New("请核对托管方式、语气和自动回复授权")
	}
	if s.Unresolved() && mode != Off {
		return ErrUncertain
	}
	if !s.Unresolved() {
		s.archive()
	}
	s.Since = now.UnixMilli()
	s.Mode = mode
	if mode != Off {
		s.Tone = tone
	}
	return nil
}

// Arrive handles a newly inserted, latest message only. Even an ineligible
// message invalidates a pending draft. A reply written while shadow drafting
// is held out for comparison and must never become that draft's example.
func (s *State) Arrive(id, body string, at int64, me, eligible bool) bool {
	if s.Mode == Off || s.Unresolved() || at <= s.Since && (at%1000 != 0 || at/1000 != s.Since/1000) {
		return false
	}
	t := s.Current
	if me && t != nil && s.Mode == Shadow && !t.Replay && t.Actual == "" && (t.Status == Queued || t.Status == Observed) && eligible && ValidText(body, 600) {
		t.Actual = body
		if t.Status == Observed {
			s.Habits.Learn(t.Draft, body)
		}
		return true
	}
	if !me && eligible && ValidText(body, 1200) {
		s.archive()
		s.Current = &Turn{ID: id, At: at, Incoming: body, Status: Queued, Ambiguous: at <= s.Since}
		return true
	}
	if t != nil && (t.Status == Queued || t.Status == Pending || t.Status == Failed) {
		t.Status = Superseded
		return true
	}
	return false
}

func (s *State) Complete(result Result, failed bool) error {
	t := s.Current
	if t == nil || t.Status != Queued || s.Mode == Off {
		return ErrChanged
	}
	t.Draft, t.Reason = result.Draft, result.Reason
	switch {
	case failed:
		t.Status = Failed
	case result.Reason == "skip":
		t.Status = Skipped
	case !ValidBody(result.Draft):
		return ErrChanged
	case s.Mode == Shadow || t.Replay:
		t.Status = Observed
		if t.Actual != "" && !t.Replay {
			s.Habits.Learn(t.Draft, t.Actual)
		}
	default:
		t.Status = Pending
	}
	return nil
}

func (s *State) Action(action string, now time.Time) error {
	t := s.Current
	if t == nil {
		return ErrChanged
	}
	switch action {
	case "dismiss":
		if t.Status != Pending && t.Status != Failed && t.Status != Queued {
			return ErrChanged
		}
		t.Status = Dismissed
	case "retry":
		if t.Status != Failed || s.Mode == Off {
			return ErrChanged
		}
		t.Status, t.Reason = Queued, ""
	case "checked":
		if t.Status != Unknown && !(t.Status == Sending && now.UnixMilli()-t.SentAt >= 60000) {
			return ErrChanged
		}
		t.Status = Dismissed
		t.Reason = "checked"
	default:
		return ErrChanged
	}
	return nil
}

// Claim is persisted before dispatch. Uncertain sends are never retried, even
// on restart. An automatic attempt cannot change the exact reviewed text.
func (s *State) Claim(id, body string, automatic bool, now time.Time) error {
	t := s.Current
	if t == nil || t.ID != id || t.Replay || t.Status != Pending || !ValidBody(body) ||
		(s.Mode != Confirm && s.Mode != Auto) {
		return ErrChanged
	}
	if automatic && (s.Mode != Auto || t.Ambiguous || t.Draft != body || t.Reason != "" || !SafeExchange(t.Incoming, body) || now.UnixMilli()-t.At > 5*60*1000 || t.At > now.UnixMilli()) {
		return ErrChanged
	}
	t.Status, t.Actual, t.Automatic, t.SentAt = Sending, body, automatic, now.UnixMilli()
	return nil
}

func (s *State) Finish(id, ref string, unknown, rejected bool) error {
	t := s.Current
	if t == nil || t.ID != id || t.Status != Sending {
		return ErrChanged
	}
	switch {
	case unknown:
		t.Status, t.Reason = Unknown, "receipt"
	case rejected:
		t.Status, t.Reason = Dismissed, "refused"
	default:
		t.Status, t.Reference = Sent, ref
		if !t.Automatic {
			s.Habits.Learn(t.Draft, t.Actual)
		}
	}
	return nil
}

// Rehearse never displaces a live request or creates a sendable draft.
func (s *State) Rehearse(t *Turn) error {
	if s.Mode != Shadow || t == nil || !t.Replay || t.Status != Queued || s.Current != nil && (s.Current.Status == Queued || s.Current.Status == Observed && s.Current.Actual == "") {
		return ErrChanged
	}
	s.archive()
	s.Current = t
	return nil
}
