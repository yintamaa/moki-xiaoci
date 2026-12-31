package autoreply

import (
	"strings"
	"unicode/utf8"
)

// Habits records repeated editing choices, never the edited names, facts or
// wording. Only changes in style move a score and opposite edits undo it.
type Habits struct {
	Length      int
	Formal      int
	Punctuation int
	Emoji       int
	Particle    int
	Edits       int
}

func (h *Habits) Learn(before, after string) {
	before, after = strings.TrimSpace(before), strings.TrimSpace(after)
	if before == after || before == "" || !Human(after) {
		return
	}
	add := func(n *int, d int) { *n = max(-4, min(4, *n+d)) }
	a, b := utf8.RuneCountInString(before), utf8.RuneCountInString(after)
	if a >= b+3 && a*3 >= b*4 {
		add(&h.Length, -1)
	}
	if b >= a+3 && b*3 >= a*4 {
		add(&h.Length, 1)
	}
	delta := func(n *int, f func(string) bool) {
		if f(before) != f(after) {
			if f(after) {
				add(n, 1)
			} else {
				add(n, -1)
			}
		}
	}
	delta(&h.Formal, func(s string) bool { return strings.Contains(s, "您") || strings.Contains(s, "烦请") })
	delta(&h.Punctuation, func(s string) bool {
		return strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "。") || strings.HasSuffix(s, "！")
	})
	delta(&h.Emoji, func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x1f300 && r <= 0x1faff || r >= 0x2600 && r <= 0x27bf })
	})
	delta(&h.Particle, func(s string) bool { return strings.ContainsAny(s, "啦呀哈哒哇哦呢") })
	h.Edits++
}

func (h Habits) Summary() string {
	var terms []string
	term := func(n int, less, more string) {
		if n <= -2 {
			terms = append(terms, less)
		} else if n >= 2 {
			terms = append(terms, more)
		}
	}
	term(h.Length, "尽量简短", "多用完整句")
	term(h.Formal, "用平常称呼", "常用敬语")
	term(h.Punctuation, "句末少用标点", "保留句末标点")
	term(h.Emoji, "少用表情", "偶尔用表情")
	term(h.Particle, "少用语气词", "语气自然，常用语气词")
	return strings.Join(terms, "，")
}

// Style takes human-authored lines newest first. An explicit card supersedes
// examples. Repeated edits refine the voice even before three samples exist.
func Style(card string, h Habits, lines []string) (string, []string) {
	if card = strings.TrimSpace(card); card != "" {
		return card, nil
	}
	var samples []string
	size := 0
	for _, s := range lines {
		s = strings.TrimSpace(s)
		if !Human(s) || size+len(s) > 4096 {
			continue
		}
		samples = append(samples, s)
		size += len(s)
		if len(samples) == 8 {
			break
		}
	}
	profile := h.Summary()
	if len(samples) < 3 && profile == "" {
		profile = "样本较少，保持简短自然，避免猜测称呼。"
	}
	return profile, samples
}

// VoiceGuide keeps private example wording out of persistent Agent tasks.
// Explicit preferences win. With enough examples use only aggregate habits.
func VoiceGuide(in Input) string {
	if in.Tone != "" || len(in.Samples) < 3 {
		return in.Tone
	}
	var short, informal, punctuation, emoji, particle int
	for _, s := range in.Samples {
		if utf8.RuneCountInString(s) <= 16 {
			short++
		}
		if !strings.Contains(s, "您") {
			informal++
		}
		if strings.HasSuffix(s, "。") || strings.HasSuffix(s, "！") || strings.HasSuffix(s, ".") {
			punctuation++
		}
		if strings.ContainsFunc(s, func(r rune) bool { return r >= 0x1f300 && r <= 0x1faff || r >= 0x2600 && r <= 0x27bf }) {
			emoji++
		}
		if strings.ContainsAny(s, "啦呀哈哒哇哦呢") {
			particle++
		}
	}
	var terms []string
	n := len(in.Samples)
	if short*2 >= n {
		terms = append(terms, "尽量简短")
	}
	if informal*2 < n {
		terms = append(terms, "常用敬语")
	}
	if punctuation*2 < n {
		terms = append(terms, "句末少用标点")
	}
	if emoji >= 2 {
		terms = append(terms, "偶尔用表情")
	}
	if particle >= 2 {
		terms = append(terms, "语气自然，常用语气词")
	}
	return strings.Join(terms, "，")
}
