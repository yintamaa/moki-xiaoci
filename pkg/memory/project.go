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

// Prefer the named API. If the index only lists the file, a qualified
// verb such as encodeVarint or encode_varint still names its subject.
var namedAPI = regexp.MustCompile(`\b(?i:encode|decode|parse|format|read|write|load|save|render|validate)([A-Z][A-Za-z0-9]{4,47}|_[A-Za-z0-9]{5,47})\b`)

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
	if len(q.components) > 0 {
		for _, match := range namedAPI.FindAllStringSubmatch(text, 16) {
			if strings.EqualFold(match[0], q.components[0]) {
				q.componentSubject = strings.ToLower(strings.TrimPrefix(match[1], "_"))
				if !slices.Contains(q.Trigrams, q.componentSubject) {
					q.Trigrams = append(q.Trigrams, q.componentSubject)
				}
				break
			}
		}
	}
	return q
}

// PathHistory selects only the implementation paths of authorized
// co-change records. The host uses this pass only on an empty Git preview.
func (q Query) PathHistory(text string) (Query, bool) {
	if !q.Worker || q.Binding == "" || len(q.Projects) != 1 || len(q.components) > 0 || q.HistorySymbol != "" {
		return Query{}, false
	}
	q.pathHints = projectfiles.HistoryFor(text)
	if q.pathHints == nil {
		return Query{}, false
	}
	q.Pairs = nil
	q.Trigrams = q.pathHints.Terms()
	return q, true
}

func (q Query) HistoryOnly() bool { return q.pathHints != nil }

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

const (
	sourceList = "\n涉及实现："
	testList   = "\n同次修改的测试："
)

// GitChangeText keeps the indexer's existing record format. The caller
// supplies a vetted subject and bounded lists of tracked paths.
func GitChangeText(label, date, id, subject, sources, tests string) string {
	return label + " · " + date + " · " + id + "\n" + subject + sourceList + sources + testList + tests +
		"\n只说明这些文件一起改过，需核对当前实现和回归范围。"
}

// Search commit subjects and filenames, never the labels or explanatory
// text that the Git importer appends to every co-change record.
func historyContent(h Hit) (files, facts string, ok bool) {
	if h.Kind != "研发经验" || h.State != "linked" || !strings.Contains(h.Source, "(history)/") {
		return "", "", false
	}
	_, subject, _ := strings.Cut(h.Title, " · ")
	_, paths, ok := strings.Cut(h.Body, sourceList)
	if !ok {
		return "", "", false
	}
	files, tests, ok := strings.Cut(paths, testList)
	if !ok {
		return "", "", false
	}
	tests, _, _ = strings.Cut(tests, "\n")
	files, _, _ = strings.Cut(files, "（共 ")
	tests, _, _ = strings.Cut(tests, "（共 ")
	return files, strings.ToLower(subject + "\n" + files + "\n" + tests), true
}

// Focused results take precedence over repeated matches of incidental
// words such as "admin" or "index" in a large manual. Never displace the
// user's own rules or silently extend the caller's authorized result set.
func (q Query) ProjectHits(hits []Hit) []Hit {
	if q.HistoryOnly() {
		for _, h := range hits {
			files, _, ok := historyContent(h)
			if !ok {
				continue
			}
			for file := range strings.SplitSeq(files, "、") {
				if q.pathHints.Match(file) {
					return []Hit{h}
				}
			}
		}
		return nil
	}
	if len(q.components) == 0 && q.HistorySymbol == "" {
		return hits
	}
	var saved, selected, related, others []Hit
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
		if q.componentSubject != "" && strings.Contains(text, q.componentSubject) {
			related = append(related, h)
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
		if len(related) > 0 {
			return append(saved, related...)
		}
		// One incidental word should not use all five reference slots.
		return append(saved, others[:min(1, len(others))]...)
	}
	return append(saved, selected...)
}

var shortSubject = regexp.MustCompile(`^(?:修复|检查|排查|调整|修改|改进|优化|核对|查看|处理|测试)?([\p{L}\p{N}]{2})$`)

// ProjectRelevant adds a precision check only to automatically accepted
// lessons. An isolated two-letter topic is intentional. Inside a longer
// request, require a more specific phrase or two distinct matches.
func (q Query) ProjectRelevant(h Hit, exact bool, text string) bool {
	if !h.Relevant {
		return q.WorkspaceDefault(h)
	}
	if !exact && len(q.components) == 0 && q.HistorySymbol == "" && !q.HistoryOnly() {
		if _, facts, ok := historyContent(h); ok {
			for _, term := range q.Trigrams {
				if strings.Contains(facts, term) {
					return true
				}
			}
			for _, pair := range q.Pairs {
				if strings.Contains(facts, pair.Text) {
					return true
				}
			}
			return false
		}
	}
	if exact || h.Kind != "经验" || h.Binding == "" || !strings.HasPrefix(h.Slot, "lesson/") {
		return true
	}
	body := strings.ToLower(h.Body)
	const particles = "的了与和或在时"
	for _, term := range q.Trigrams {
		if utf8.RuneCountInString(strings.Trim(term, particles)) >= 3 && strings.Contains(body, term) {
			return true
		}
	}
	hits := 0
	for _, p := range q.Pairs {
		if strings.Trim(p.Text, particles) != p.Text || !strings.Contains(body, p.Text) {
			continue
		}
		hits++
		if hits >= 2 {
			return true
		}
		for _, word := range strings.Fields(text) {
			if m := shortSubject.FindStringSubmatch(strings.Trim(word, "。！？,，.?!")); m != nil && strings.EqualFold(m[1], p.Text) {
				return true
			}
		}
	}
	return false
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

// Modifiers common to unrelated development tasks can create multiple
// overlapping matches ("自定", "定义", "自定义"). Split before tokenizing,
// without touching API names or the user's original instructions.
var genericModifier = regexp.MustCompile(`自定义|回归(?:用例|测试)|\bcustom\b`)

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
	if genericModifier.FindString(text) != text {
		text = genericModifier.ReplaceAllString(text, " ")
	}
	terms, pairs := 0, 0
	add := func(word string) {
		if strings.Trim(word, "0123456789") == "" || strings.EqualFold(word, q.Projects[0]) {
			return // dates, sample inputs and the repository name dominate large changelogs
		}
		switch word {
		case "增加", "新增", "修改", "保留", "保持", "原有", "现有", "返回", "边界", "异常":
			// Prefer the surrounding subject (异常组, 误差边界). A standalone
			// two-character request still counts as an explicit topic.
			if word != text {
				return
			}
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
	for _, term := range append(slices.Clone(q.components), q.componentSubject) {
		if term == "" {
			continue
		}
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
