package memory

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yintamaa/life-agent/pkg/projectfiles"
)

var (
	// Documents, presentation, packaging and measurements can refer to an
	// API without sharing the implementation problem behind a lesson.
	lessonArtifact = regexp.MustCompile(`(?i)文档|教程|手册|词条|译文|翻译|排版|侧栏|导航|截图|图片|插图|示意图|图表|主题色|配色|高亮|性能|基准|元数据|包导出|版权|` +
		`\b(?:docs?|documentation|manual|tutorial|translations?|layout|theme|benchmark|metadata|copyright)\b`)
	lessonID     = regexp.MustCompile(`[a-z][a-z0-9]*(?:[_-][a-z0-9]+)*`)
	qualifiedID  = regexp.MustCompile(`\b[a-z_][a-z0-9_]*\.[a-z][a-z0-9_]{2,}\b`)
	compoundID   = regexp.MustCompile(`\b[A-Za-z][a-z0-9]+(?:[_-]?[A-Z][a-z0-9]+|[_-][a-z][a-z0-9]+)+\b`)
	wordBreak    = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	lessonShort  = regexp.MustCompile(`^(?:修复|检查|排查|调整|修改|改进|优化|核对|查看|处理|测试)?([\p{Han}]{2,4})$`)
	lessonPhrase = regexp.MustCompile(`[\p{Han}]{2,}`)
	lessonNoun   = regexp.MustCompile(`的([\p{Han}]{4,8})$`)
)

// FTS must find parse_args when a follow-up only names parseArgs.
// Bound the number of additional whole names, without adding "parse"
// or "args" as standalone terms.
func (q *Query) addIdentifierSpellings(text string) {
	for _, name := range compoundID.FindAllString(text, 4) {
		if len(name) > 48 {
			continue
		}
		snake := strings.ToLower(wordBreak.ReplaceAllString(strings.ReplaceAll(name, "-", "_"), "${1}_${2}"))
		for _, spelling := range []string{snake, strings.ReplaceAll(snake, "_", "-"), historyKey(snake)} {
			if !slices.Contains(q.Trigrams, spelling) && !strings.EqualFold(spelling, q.Projects[0]) {
				q.Trigrams = append(q.Trigrams, spelling)
			}
		}
	}
}

// A single word in a long issue can activate an unrelated lesson.
// Keep explicit short topics and whole identifiers. Require independent
// matches for prose. These checks never apply to a user's fixed rules.
func (q Query) matchesLesson(text, body string) bool {
	body = strings.ToLower(body)
	ids := lessonID.FindAllString(body, -1)
	for i, w := range ids {
		ids[i] = historyKey(w)
	}
	var project string
	if len(q.Projects) == 1 {
		project = q.Projects[0]
	}
	var clues []string
	detailed := detailedIssue(text)
	if q.componentSubject != "" && slices.Contains(ids, q.componentSubject) {
		if !detailed {
			return true
		}
		clues = append(clues, q.componentSubject)
	}
	// A complete API spelling suffices in a short question. For longer
	// issues the same spelling participates in the clue check below.
	if !detailed {
		for _, name := range compoundID.FindAllString(text, 4) {
			if len(name) <= 48 && !strings.EqualFold(name, project) && slices.Contains(ids, historyKey(strings.ToLower(name))) {
				return true
			}
		}
	}
	text = genericOutcome.ReplaceAllString(strings.ToLower(text), " ")
	text = genericModifier.ReplaceAllString(text, " ")
	for field := range strings.SplitSeq(text, "\n") {
		field = strings.Trim(field, " \t。！？,，.?!")
		if m := lessonShort.FindStringSubmatch(field); m != nil && shortLessonSubject(body, m[1]) {
			return true
		}
		if m := lessonNoun.FindStringSubmatch(field); m != nil && strings.Contains(body, m[1]) {
			return true
		}
	}
	names := lessonID.FindAllString(text, 48)
	var platform bool
	for _, w := range names {
		key := historyKey(w)
		if len(key) < 3 || !slices.Contains(ids, key) || strings.EqualFold(project, w) {
			continue
		}
		if projectfiles.IsPlatform(w) {
			platform = true
			continue
		}
		if key == w && !slices.Contains(q.Trigrams, w) {
			continue
		}
		if !detailed && len(key) >= 4 && (len(names) == 1 || strings.HasPrefix(strings.TrimSpace(text), w) ||
			strings.Contains(text, "."+w) || key == q.HistoryTerm()) {
			return true
		}
		clues = append(clues, w)
	}
	if !detailed && platform && len(clues) > 0 {
		return true
	}
	// A type name can corroborate an API match across languages. Do not
	// search the index for a common type or let it select a lesson by itself.
	if detailed && slices.ContainsFunc(clues, func(c string) bool { return typeName[c] == "" }) &&
		(sharedType(names, body) || sharedType(ids, text)) {
		return true
	}
	// An issue about one API shouldn't pick up another API's lesson
	// because both use strings or report a comparison failure.
	if len(clues) == 0 && len(ids) > 0 && (q.HistoryTerm() != "" || qualifiedID.MatchString(text)) {
		return false
	}
	otherArtifact := detailed && lessonArtifact.MatchString(text) && !lessonArtifact.MatchString(body)
	return corroboratedLesson(text, body, clues, otherArtifact)
}

var typeName = map[string]string{
	"int": "整数", "integer": "整数", "float": "浮点",
	"str": "字符串", "string": "字符串", "bool": "布尔", "boolean": "布尔",
}

func sharedType(names []string, other string) bool {
	for _, name := range names {
		if term := typeName[name]; term != "" && strings.Contains(other, term) {
			return true
		}
	}
	return false
}

// A named component can be the entire topic of a short follow-up.
// Longer descriptions often concern a different behavior of that same
// component. Count the shared name as one clue and look for another.
func detailedIssue(text string) bool {
	chars := 0
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			chars++
		}
	}
	return chars >= 20 || len(strings.Fields(text)) >= 10
}

func shortLessonSubject(body, subject string) bool {
	if strings.Contains(body, subject) {
		return true
	}
	// An explicit short topic like 日期精度 can join two distinct
	// subjects that occur separately in the lesson (日期, 显示精度).
	rs := []rune(subject)
	if len(rs) != 4 {
		return false
	}
	a, b := string(rs[:2]), string(rs[2:])
	return a != b && strings.Contains(body, a) && strings.Contains(body, b)
}

func corroboratedLesson(text, body string, clues []string, otherArtifact bool) bool {
	// Count a shared phrase once even if FTS found several overlapping
	// pairs or trigrams. A learned body contains at most 500 characters.
	for _, chunk := range lessonPhrase.FindAllString(body, -1) {
		for rs := []rune(chunk); len(rs) >= 2; {
			n := 1
			for n < len(rs) && strings.Contains(text, string(rs[:n+1])) {
				n++
			}
			word := strings.Trim(string(rs[:n]), "的了与和或在时")
			rs = rs[n:]
			if utf8.RuneCountInString(word) < 2 {
				continue
			}
			switch word {
			case "增加", "新增", "用于", "具体", "行为", "检查", "通过", "验证", "测试", "回归", "保留", "返回", "保持", "避免", "处理", "成功", "失败",
				"断言", "不能", "消息", "提示", "结果", "修改", "输入", "输出", "调用", "覆盖":
				continue
			}
			clues = append(clues, word)
		}
	}
	for i, a := range clues {
		pos := strings.Index(text, a)
		for _, b := range clues[:i] {
			j := strings.Index(text, b)
			if strings.Contains(a, b) || strings.Contains(b, a) {
				continue
			}
			// An identifier touching a Han phrase still supplies two
			// distinct clues. Parts of a qualified name do not.
			if (a[0] < utf8.RuneSelf) != (b[0] < utf8.RuneSelf) {
				// A lone short term (such as 目录) next to the same API is weak
				// evidence across topics. Two independent phrases still suffice.
				word := a
				if word[0] < utf8.RuneSelf {
					word = b
				}
				if otherArtifact && utf8.RuneCountInString(word) < 4 {
					continue
				}
				return true
			}
			if strings.Contains(text, a+"."+b) || strings.Contains(text, b+"."+a) {
				continue
			}
			// Two pieces of a single compound in the query also count once.
			if (pos+len(a) < j || j+len(b) < pos) && !strings.Contains(text, a+b) && !strings.Contains(text, b+a) {
				return true
			}
		}
	}
	return false
}
