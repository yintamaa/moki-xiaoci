// Package projectfiles ranks repository-relative paths. It has no filesystem
// access. The caller supplies a trusted checkout's tracked file names.
package projectfiles

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Class only considers source and test code. Never turn a dotfile, link
// target, generated asset or arbitrary file name into a prompt fragment.
func Class(file string) string {
	if !utf8.ValidString(file) || len(file) > 220 || path.Clean(file) != file || strings.HasPrefix(file, "/") {
		return ""
	}
	for _, r := range file {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !strings.ContainsRune("-._/+@ ", r) {
			return ""
		}
	}
	lower := strings.ToLower(file)
	test := false
	for segment := range strings.SplitSeq(lower, "/") {
		if strings.HasPrefix(segment, ".") || strings.HasPrefix(segment, "-") {
			return ""
		}
		switch segment {
		case "vendor", "node_modules", "third_party", "dist", "build", "target", "generated", "coverage", "secrets", "credentials", "testdata":
			return ""
		case "test", "tests", "testing", "__tests__", "spec", "androidtest", "uitests":
			test = true
		}
	}
	ext := path.Ext(lower)
	switch ext {
	case ".go", ".rs", ".py", ".java", ".kt", ".kts", ".swift", ".m", ".mm", ".c", ".cc", ".cpp", ".cxx", ".h", ".hpp",
		".ts", ".mts", ".cts", ".tsx", ".jsx", ".js", ".mjs", ".cjs", ".vue", ".svelte",
		".rb", ".php", ".cs", ".scala", ".ex", ".exs", ".sh", ".dart", ".lua", ".sql":
	default:
		return ""
	}
	base := strings.TrimSuffix(path.Base(lower), ext)
	if strings.HasSuffix(base, ".min") || strings.HasSuffix(base, ".generated") || strings.HasSuffix(base, ".pb") {
		return ""
	}
	if test || strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test") || strings.HasSuffix(base, "_spec") ||
		strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".spec") || strings.HasSuffix(base, ".cy") ||
		base == "conftest" || strings.HasSuffix(strings.TrimSuffix(path.Base(file), path.Ext(file)), "Test") || strings.HasSuffix(strings.TrimSuffix(path.Base(file), path.Ext(file)), "Tests") {
		return "test"
	}
	return "source"
}

var (
	word      = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_]{2,63}|[\p{Han}]{2,16}`)
	piece     = regexp.MustCompile(`[A-Z]?[a-z]+|[A-Z]+[0-9]*`)
	issuePath = regexp.MustCompile(`(?i)(?:https?://[a-z0-9.-]+/)?[a-z0-9_.-]+/[a-z0-9_.-]+(?:[ \t]*#|/issues/)([0-9]+)`)
	coding    = regexp.MustCompile(`(?i)代码|修复|排查|实现|仓库|回归|单测|报错|重构|函数|接口|#[0-9]+|\b(?:bug|issue|fix|test|class|method|regression|refactor)\b|\.(?:go|tsx?|jsx?|py|java|kt|swift|rs|cpp|cs|rb|vue)\b`)
)

func Coding(text string) bool { return coding.MatchString(text) }

func keywords(text string) map[string]int {
	terms := map[string]int{}
	add := func(k string, weight int) {
		k = strings.ToLower(k)
		switch k {
		case "map", "string", "bool", "boolean", "float", "int64", "uint64", "object", "none", "null":
			weight = 1
		case "test", "tests", "testing", "src", "app", "lib", "internal", "main", "index", "source", "code", "project",
			"fix", "issue", "bug", "the", "for", "and", "with", "that", "this", "from", "does", "not", "use", "all", "false", "true", "should", "please", "error", "check", "return":
			return
		}
		if len(k) >= 3 {
			terms[k] = max(terms[k], weight)
		}
	}
	for _, token := range word.FindAllString(text, 80) {
		add(token, 5)
		for _, part := range piece.FindAllString(token, -1) {
			add(part, 2)
		}
	}
	return terms
}

type ranked struct {
	file  string
	score int
}

// Suggest returns a small deterministic mix of implementation and test paths.
// An exact path or filename beats a directory hit. Don't fill with unrelated files.
func Suggest(text string, files []string) []string {
	return Locate(text, "", files, nil)
}

// Locate gives the named component priority over the values in the example.
// If the names don't identify both halves, consult the host's index once.
// Only names from files may be returned, never extra paths from the lookup.
func Locate(text, project string, files []string, lookup func(terms, candidates []string) []string) []string {
	text = issuePath.ReplaceAllString(text, "#$1")
	terms := keywords(text)
	delete(terms, strings.ToLower(project))
	if len(terms) == 0 {
		return nil
	}
	query := strings.ToLower(text)
	focus := Focus(text, project)
	keys := make([]string, len(focus))
	for i, id := range focus {
		keys[i] = compactName(id)
	}
	strong := map[string]bool{}
	buckets := map[string][]ranked{}
	var sources, tests []string
	for _, f := range files {
		kind := Class(f)
		if kind == "" {
			continue
		}
		if lookup != nil {
			if kind == "source" {
				sources = append(sources, f)
			} else {
				tests = append(tests, f)
			}
		}
		name := strings.ToLower(f)
		base := path.Base(name)
		stem := strings.TrimSuffix(base, path.Ext(name))
		stem = strings.TrimPrefix(stem, "test_")
		stem = strings.TrimSuffix(strings.TrimSuffix(stem, "_test"), ".test")
		score := 0
		switch {
		case strings.Contains(query, name):
			score = 200
		case strings.Contains(query, base):
			score = 160
		default:
			score = 8 * terms[stem]
			for _, p := range strings.FieldsFunc(stem, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
				if p != stem {
					score += 3 * terms[p]
				}
			}
			if len(stem) > 3 && strings.HasSuffix(stem, "s") {
				score = max(score, 8*terms[strings.TrimSuffix(stem, "s")])
			}
			key := compactName(stem)
			for i, token := range keys {
				if key == token || key == token+"s" {
					score = 120 - i*10
					break
				}
			}
			if score == 0 {
				continue
			}
		}
		for part := range strings.SplitSeq(path.Dir(name), "/") {
			if part != stem {
				score += terms[part]
			}
		}
		strong[kind] = strong[kind] || score >= 90
		buckets[kind] = append(buckets[kind], ranked{f, score})
	}
	if lookup != nil && len(focus) > 0 && (!strong["source"] || !strong["test"]) {
		if strong["source"] {
			sources = nil
		}
		if strong["test"] {
			tests = nil
		}
		candidates := append(sources, tests...)
		if len(candidates) == 0 {
			return shortlist(buckets)
		}
		refs := make(map[string]bool)
		for _, f := range lookup(focus, slices.Clone(candidates)) {
			refs[f] = true
		}
		for _, kind := range []string{"source", "test"} {
			if strong[kind] {
				continue
			}
			for i, r := range buckets[kind] {
				if refs[r.file] {
					buckets[kind][i].score += 75
					delete(refs, r.file)
				}
			}
		}
		for _, f := range candidates {
			if !refs[f] {
				continue
			}
			if kind := Class(f); kind != "" && !strong[kind] {
				buckets[kind] = append(buckets[kind], ranked{f, 75})
			}
		}
	}
	if len(buckets) == 0 && len(focus) == 0 && Coding(text) {
		// Do not search file contents for translated terms or use them
		// as project identifiers. These are path hints only.
		addPathHints(text, files, buckets)
	}
	return shortlist(buckets)
}

// A report written entirely in Chinese may not share any identifiers
// with an English source tree. Match complete path components, falling
// back to a directory only if the same term isn't in a file name.
func pathHints(text string) map[string]string {
	terms := make(map[string]string)
	for label, words := range map[string]string{
		"断言": "assert assertion", "差异": "diff", "比较": "compare", "序列": "sequence",
		"文本": "text", "字符": "text", "中文": "text", "对齐": "align", "缓存": "cache", "路由": "route router",
		"解析": "parse parser", "配置": "config", "重试": "retry", "超时": "timeout",
		"查询": "query", "过滤": "filter", "排序": "sort", "上传": "upload", "下载": "download",
		"编码": "encode encoder", "解码": "decode decoder", "序列化": "serialize serializer",
	} {
		if strings.Contains(text, label) {
			for word := range strings.FieldsSeq(words) {
				terms[word] = words
			}
		}
	}
	if (terms["compare"] != "" || terms["assertion"] != "") && strings.Contains(text, "[") && strings.Contains(text, "]") {
		terms["sequence"] = "sequence"
	}
	if terms["compare"] != "" && terms["text"] != "" && strings.Contains(text, "差异") {
		terms["assertion"] = "assert assertion"
	}
	if terms["serialize"] != "" {
		delete(terms, "sequence")
	}
	return terms
}

// HistoryHints limits a fallback Git history search to paths with two
// independent cues. Do not use translations to search source contents.
type HistoryHints struct{ terms map[string]string }

func HistoryFor(text string) *HistoryHints {
	if !Coding(text) {
		return nil
	}
	terms := pathHints(text)
	first := ""
	for _, group := range terms {
		if first != "" && group != first {
			return &HistoryHints{terms: terms}
		}
		first = group
	}
	return nil
}

// Terms narrows the host's search. Match still has to check each path.
func (h *HistoryHints) Terms() []string { return slices.Sorted(maps.Keys(h.terms)) }

// Match requires two different cues on one implementation path,
// including a token in the file name. Directory mentions alone are weak.
func (h *HistoryHints) Match(file string) bool {
	if Class(file) != "source" {
		return false
	}
	_, match := pathScore(h.terms, file)
	return match
}

func pathScore(terms map[string]string, file string) (int, bool) {
	name := strings.ToLower(file)
	score := 0
	first := ""
	distinct := false
	add := func(part string, weight int) {
		if group := terms[part]; group != "" {
			score += weight
			if first != "" && first != group {
				distinct = true
			}
			first = group
		}
	}
	for _, token := range strings.FieldsFunc(strings.TrimSuffix(path.Base(name), path.Ext(name)), func(c rune) bool {
		return c == '_' || c == '-' || c == '.'
	}) {
		add(token, 8)
	}
	filenameMatch := score > 0
	for part := range strings.SplitSeq(path.Dir(name), "/") {
		add(part, 1)
	}
	return score, filenameMatch && distinct
}

func addPathHints(text string, files []string, buckets map[string][]ranked) {
	terms := pathHints(text)
	if len(terms) == 0 {
		return
	}
	for _, f := range files {
		kind := Class(f)
		if kind == "" {
			continue
		}
		if score, _ := pathScore(terms, f); score > 0 {
			buckets[kind] = append(buckets[kind], ranked{f, score})
		}
	}
}

func shortlist(buckets map[string][]ranked) []string {
	var paths []string
	for _, key := range []string{"source", "test"} {
		x := buckets[key]
		slices.SortFunc(x, func(a, b ranked) int {
			if a.score != b.score {
				return b.score - a.score
			}
			if len(a.file) != len(b.file) {
				return len(a.file) - len(b.file)
			}
			return strings.Compare(a.file, b.file)
		})
		// A common filename in several packages shouldn't crowd all the
		// other components out of a three-path shortlist.
		seen := map[string]bool{}
		start := len(paths)
		var extra []string
		for _, v := range x {
			name := strings.ToLower(path.Base(v.file))
			if seen[name] {
				if len(extra) < 2 {
					extra = append(extra, v.file)
				}
				continue
			}
			seen[name] = true
			paths = append(paths, v.file)
			if len(paths)-start == 3 {
				break
			}
		}
		paths = append(paths, extra[:min(len(extra), 3-(len(paths)-start))]...)
	}
	return paths
}

func compactName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r == '.' {
			return -1
		}
		return r
	}, s)
}

// IsPlatform distinguishes a platform name from a specific component.
func IsPlatform(name string) bool {
	switch strings.ToLower(name) {
	case "windows", "linux", "macos", "android", "darwin", "unix", "win32", "ios":
		return true
	}
	return false
}

// Focus selects a few named components mentioned in both the title and
// description. Common words, the project label and numeric examples carry
// little information in a large project's archive.
func Focus(query, project string) []string {
	// In a pasted issue the owner often occurs in every import. Never
	// grep all source files for an owner or hosting domain.
	query = issuePath.ReplaceAllString(query, "#$1")
	title, body, hasBody := strings.Cut(query, "\n")
	pasted := !hasBody && strings.Contains(title, "#")
	tokens := word.FindAllString(title, 24)
	repeated := map[string]bool{}
	for _, w := range word.FindAllString(body, 160) {
		repeated[strings.ToLower(w)] = true
	}
	var ids []string
	var platform string
	weights := keywords(title)
	for _, w := range tokens {
		k := strings.ToLower(w)
		if k[0] < 'a' || k[0] > 'z' || len(k) < 4 || len(k) > 48 || weights[k] <= 1 || strings.EqualFold(k, project) || slices.Contains(ids, k) {
			continue
		}
		if hasBody && !repeated[k] {
			continue
		}
		if !hasBody && !pasted && !strings.ContainsAny(w, "_") && !strings.Contains(title, "."+w) && strings.ToLower(w) == w {
			continue
		}
		if IsPlatform(k) {
			// A platform alone can be useful. Prefer a named component on it.
			if platform == "" {
				platform = k
			}
			continue
		}
		switch k {
		case "build", "failed", "version", "when", "only", "class", "method", "help", "function", "using", "about", "into", "after", "before", "support", "update", "would", "while", "need", "change", "file", "files", "missing", "failure", "request", "example", "setup", "ticket", "make", "create", "project", "will", "invalid", "data", "default", "please", "result", "debug":
			continue
		}
		if strings.HasSuffix(k, "error") || strings.HasSuffix(k, "exception") {
			continue
		}
		ids = append(ids, k)
		if pasted || len(ids) == 3 {
			break
		}
	}
	if len(ids) == 0 && platform != "" {
		return []string{platform}
	}
	return ids
}
