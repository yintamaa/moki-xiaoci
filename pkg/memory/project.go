package memory

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yintamaa/life-agent/pkg/projectfiles"
)

var testName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{2,35}(?:\.(?:spec|test))?\.[a-zA-Z]{1,6}$`)

// Check the original demand as well as the text of any proposed lesson.
func AllowsProjectLesson(title, goal, criteria string) bool {
	request := strings.Join([]string{title, goal, criteria}, "\n")
	return !decline.MatchString(request) && !skipKnowledge.MatchString(request) && !SkipContext(request)
}

// RegressionNote is a factual lookup hint when a reviewer supplies no lesson.
// The host must verify both runs, the review and user acceptance before learning.
// Include only a test basename whose component was named by the user. Never
// save input text, paths, assertions or tool output to manufacture a lesson.
func RegressionNote(ws Workspace, title, goal, criteria string, tests []string) string {
	if !EligibleSource(strings.Join([]string{title, goal, criteria}, "\n")) {
		return ""
	}
	q := ProjectPlan(ws, title, goal, criteria)
	for _, file := range tests {
		name := path.Base(file)
		if !testName.MatchString(name) || !EligibleSource(name) {
			continue
		}
		stem, _, _ := strings.Cut(strings.ToLower(name), ".")
		stem = strings.TrimPrefix(strings.TrimSuffix(stem, "_test"), "test_")
		for _, component := range q.components {
			if historyKey(stem) == historyKey(component) {
				return component + " 的修复涉及测试文件 " + name + "。同组测试在旧实现检出缺陷，在候选版本通过。"
			}
		}
	}
	return ""
}

var issueNumber = regexp.MustCompile(`^[0-9]+(?:[.)\]]?$|[。！？、，；：][^#]*$)`)

// A named flag or lookup can be more discriminating than the class
// mentioned alongside it. Keep "--" and "__", including in field__lookup.
var issueSymbol = regexp.MustCompile(`(?:__|--)[a-z][a-z0-9_-]+`)

var skipKnowledge = regexp.MustCompile(`(?i)(?:不用(?:查|引用|参考)?|别用|不要(?:使用|查|用|引用|参考)|不(?:查|用|引用|参考|使用)|跳过|忽略)(?:任何|已有|项目|之前的|自动)*(?:知识库|项目知识|记忆)|\b(?:skip|ignore|without|do not use|don't use) (?:the |project )*knowledge base\b`)

// ProjectPlan is a preview query, not a grant. Trust only the configured
// target and give acceptance criteria a turn even after a long goal.
func ProjectPlan(ws Workspace, title, goal, criteria string) Query {
	text := strings.Join([]string{title, goal, criteria}, "\n")
	q := PlanFor(text, ws, true)
	if len(q.Projects) != 1 || SkipContext(text) || skipKnowledge.MatchString(text) {
		return Query{}
	}
	q.Trigrams, q.Pairs = nil, nil
	for _, field := range []string{goal, criteria, title} {
		q.addProjectTerms(field)
	}
	q.components = projectfiles.Focus(text, ws.Name)
	described := issueSymbol.FindAllString(strings.ToLower(goal), 64)
	for _, name := range issueSymbol.FindAllString(strings.ToLower(title), 8) {
		if len(name) <= 48 && slices.Contains(described, name) {
			q.HistorySymbol = name
			break
		}
	}
	// A title derived from the start of a pasted issue repeats incidental
	// identifiers (paths, example values) by construction.
	if strings.HasPrefix(goal, strings.TrimSuffix(title, "…")) && strings.Contains(goal, "#") {
		ids := projectfiles.Focus(goal+"\n"+criteria, ws.Name)
		if len(ids) == 0 {
			ids = projectfiles.Focus(goal, ws.Name)
		}
		if len(ids) > 0 {
			q.components = ids[:1]
		}
	}
	return q
}

// HistoryTerm is a leading component, not every keyword in an example.
// A matching change in the same repository is a lead for investigation.
func (q Query) HistoryTerm() string {
	if len(q.components) == 0 {
		return ""
	}
	return historyKey(q.components[0])
}

// Match public API names to their common file spellings (parseArgs,
// parse_args, parse-args). Keep directory separators and extension dots.
func historyKey(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "_", ""), "-", "")
}

// Focused results take precedence over repeated matches of incidental
// words such as "admin" or "index" in a large manual. Never displace the
// user's own rules or silently extend the caller's authorized result set.
func (q Query) ProjectHits(hits []Hit) []Hit {
	if len(q.components) == 0 && q.HistorySymbol == "" {
		return hits
	}
	var saved, selected, others []Hit
	var history, exact *Hit
	primary := q.HistoryTerm()
	for _, h := range hits {
		if h.State != "linked" {
			saved = append(saved, h)
			continue
		}
		text := strings.ToLower(h.Title + "\n" + h.Body)
		literal := q.HistorySymbol != "" && slices.Contains(issueSymbol.FindAllString(text, -1), q.HistorySymbol)
		if h.Kind == "研发经验" {
			if literal && exact == nil {
				exact = &h
			}
			// Reserve at most one place. Prefer a concrete file match to
			// an incidental mention in a commit title.
			text = historyKey(text)
			if len(primary) >= 3 && strings.Contains(text, primary) && (history == nil ||
				strings.Contains(text, "/"+primary) && !strings.Contains(historyKey(strings.ToLower(history.Body)), "/"+primary)) {
				history = &h
			}
			continue
		}
		others = append(others, h)
		if literal {
			selected = append(selected, h)
			continue
		}
		for _, term := range q.components {
			if strings.Contains(text, term) {
				selected = append(selected, h)
				break
			}
		}
	}
	if exact != nil {
		history = exact
	}
	if history != nil {
		saved = append(saved, *history)
	}
	if len(selected) == 0 && history == nil {
		return append(saved, others...)
	}
	return append(saved, selected...)
}

// WorkspaceDefault recognizes explicit, broadly applicable conventions.
// A report format, a learned fact or a past lesson still needs a match.
func (q Query) WorkspaceDefault(h Hit) bool {
	if !q.Worker || q.Binding == "" || h.Binding != q.Binding || h.Kind != "偏好" ||
		h.State != "active" || len(q.Projects) != 1 || h.Project != q.Projects[0] {
		return false
	}
	topic, _, _ := strings.Cut(h.Slot, "/")
	switch topic {
	case "包管理器", "language", "回复", "输出":
		return true
	}
	return false
}

var latinWord = regexp.MustCompile(`[a-zA-Z0-9]+`)

// Remove generic outcomes before generating overlapping pairs and trigrams.
// Keep the subject in "边界值符合预期" and all original acceptance text.
var genericOutcome = regexp.MustCompile(`(?:行为|结果|输出|功能)?(?:符合预期|与预期一致)|(?:测试|用例)(?:全部|均|都)?通过|\b(?:works? as expected|(?:all )?tests? pass(?:ed)?)\b`)

// The FTS index accepts a longer phrase as a sequence of trigrams. Query
// "printing" as a unit instead of matching every unrelated word ending in
// "ing". Give each field a bounded share, including the end of a long brief.
func (q *Query) addProjectTerms(field string) {
	var words []string
	for _, w := range strings.Fields(field) {
		if !strings.HasPrefix(w, "#") {
			words = append(words, w)
		}
	}
	text := strings.ToLower(strings.Join(words, " "))
	text = genericOutcome.ReplaceAllString(text, " ")
	terms, pairs := 0, 0
	add := func(word string) {
		if strings.Trim(word, "0123456789") == "" || strings.EqualFold(word, q.Projects[0]) {
			return // dates, sample inputs and the repository name dominate large changelogs
		}
		switch word {
		case "true", "false", "fix", "bug", "dev", "issue", "ticket", "tests", "修复", "回归":
			return
		case "完成", "需要", "一个", "这个", "项目", "测试", "工作", "验证", "检查", "通过", "进行", "要求", "使用", "可以", "是否", "相关", "所有", "实现", "支持",
			"to", "at", "we", "on", "in", "of", "is", "it", "or", "as", "be", "if", "an", "no", "do", "by", "my", "up",
			"the", "and", "for", "this", "that", "with", "from", "are", "not", "can", "should", "has", "have", "use", "all", "only", "test", "check", "please":
			return
		}
		switch utf8.RuneCountInString(word) {
		case 0, 1:
			return
		case 2:
			pair := Pair{Text: word, IncludeBody: true}
			if pairs < 8 && !slices.Contains(q.Pairs, pair) {
				q.Pairs = append(q.Pairs, pair)
				pairs++
			}
		default:
			if terms < 36 && !slices.Contains(q.Trigrams, word) {
				q.Trigrams = append(q.Trigrams, word)
				terms++
			}
		}
	}
	for _, word := range latinWord.FindAllString(text, 20) {
		if len(word) <= 64 {
			add(word)
		}
	}
	runes := []rune(latinWord.ReplaceAllString(text, " "))
	parts := []string{string(runes)}
	if len(runes) > 8 {
		parts = []string{string(runes[:5]), string(runes[len(runes)-5:]), string(runes)}
	}
	for _, part := range parts {
		plan := Plan(part)
		for _, term := range plan.Trigrams {
			add(term)
		}
		for _, pair := range plan.Pairs {
			add(pair.Text)
		}
	}
}

// Passage keeps the actual hit visible even when the match was too short
// for FTS5 (two Chinese characters, for example).
func (q Query) Passage(hit Hit) string {
	if utf8.RuneCountInString(hit.Body) <= 650 {
		return hit.Body
	}
	lower := strings.ToLower(hit.Body)
	for _, term := range q.components {
		if i := strings.Index(lower, term); i >= 0 {
			at := utf8.RuneCountInString(lower[:i])
			if at > 300 {
				return "…" + string([]rune(hit.Body)[at-180:])
			}
			return hit.Body
		}
	}
	if hit.Passage != "" && strings.HasPrefix(hit.Passage, "…") {
		return hit.Passage
	}
	first := len(lower)
	for _, term := range q.Trigrams {
		if i := strings.Index(lower, strings.ToLower(term)); i >= 0 {
			first = min(first, i)
		}
	}
	if first == len(lower) {
		for _, pair := range q.Pairs {
			if i := strings.Index(lower, strings.ToLower(pair.Text)); i >= 0 {
				first = min(first, i)
			}
		}
	}
	if first < len(lower) {
		if at := utf8.RuneCountInString(lower[:first]); at > 300 {
			return "…" + string([]rune(hit.Body)[at-180:])
		}
	}
	return hit.Body
}
