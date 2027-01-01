package regression

import (
	"regexp"
	"slices"
	"strings"
)

// PythonTests names directly declared test methods or module functions.
// Dynamic tests and helpers retain file-level coverage.
type PythonTests map[string][]string

// Add considers only definitions in the two sealed blobs. No import,
// interpreter, pytest plug-in or test collection runs on the user's behalf.
func (p PythonTests) Add(file, old, current string) {
	if p == nil || !strings.HasSuffix(file, ".py") {
		return
	}
	before := pythonDefinitions(old)
	for name, body := range pythonDefinitions(current) {
		if body != "" && before[name] != body {
			p[file] = append(p[file], name)
		}
	}
	slices.Sort(p[file])
}

var (
	pythonFixture = regexp.MustCompile(`^@(?:pytest\.)?(?:fixture|yield_fixture)(?:\s|\(|$)`)
	pythonDef     = regexp.MustCompile(`^(?:async[ \t]+)?def[ \t]+(test[\pL\pN_]*)[ \t]*\(`)
	pythonClass   = regexp.MustCompile(`^class[ \t]+([\pL\pN_]+)[ \t]*(?:\(([^)]*)\))?[ \t]*:`)
)

// Keep declarations at module level or directly in conventional test
// classes. A test can contain Python source in a quoted fixture. Treat
// such text as data even if the embedded def starts in column zero.
func pythonDefinitions(src string) map[string]string {
	bodies := map[string]string{}
	var quote, owner, name string
	var classIndent, indent, start, end int
	closeBody := func() {
		if name != "" {
			if _, dup := bodies[name]; dup {
				bodies[name] = ""
			} else {
				bodies[name] = strings.TrimSpace(src[start:end])
			}
			name = ""
		}
	}
	decorator, depth, fixture := -1, 0, false
	offset := 0
	for line := range strings.SplitAfterSeq(src, "\n") {
		pos := offset
		offset += len(line)
		text := strings.TrimLeft(line, " \t")
		if text == "" || text[0] == '\n' || text[0] == '\r' || quote == "" && text[0] == '#' {
			continue
		}
		inside := quote != ""
		quote = pythonQuote(text, quote)
		if inside {
			end = offset
			continue
		}
		level := len(line) - len(text)
		if name != "" {
			// A multi-line signature can end at the original indentation.
			// Do not attach blank lines or comments ahead of the next def.
			if level > indent || level == indent && strings.HasPrefix(text, ")") {
				end = offset
				continue
			}
			closeBody()
		}
		// A regression input can be added only to a parametrize decorator.
		// Include the whole stack with its def, including continued lines.
		if decorator >= 0 && (level > depth || level == depth && strings.HasPrefix(text, ")")) {
			continue
		}
		if text[0] == '@' {
			if decorator < 0 || depth != level {
				decorator, depth, fixture = pos, level, false
			}
			fixture = fixture || pythonFixture.MatchString(text)
			continue
		}
		if decorator >= 0 {
			if level == depth {
				pos = decorator
			}
			decorator = -1
			if level == depth && fixture && pythonDef.MatchString(text) {
				continue
			}
		}
		if level == 0 {
			owner = ""
			classIndent = 0
			if m := pythonClass.FindStringSubmatch(text); m != nil {
				if strings.HasPrefix(m[1], "Test") || strings.Contains(m[2], "TestCase") {
					owner = m[1] + "."
				}
				continue
			}
		} else {
			if owner == "" {
				continue
			}
			if classIndent == 0 {
				classIndent = level
			}
			if level != classIndent {
				continue
			}
		}
		m := pythonDef.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		if level == 0 && !strings.HasPrefix(m[1], "test_") {
			continue
		}
		name, indent, start, end = owner+m[1], level, pos, offset
	}
	closeBody()
	return bodies
}

// Track Python's single- and triple-quoted literals across physical lines.
// Backslashes escape the next character, including the newline.
func pythonQuote(line, quote string) string {
	for len(line) > 0 {
		if quote != "" {
			if strings.HasPrefix(line, quote) {
				line = line[len(quote):]
				quote = ""
				continue
			}
			if line[0] == '\\' && len(line) > 1 {
				line = line[2:]
				continue
			}
		} else {
			switch line[0] {
			case '#':
				return ""
			case '\'', '"':
				quote = line[:1]
				if len(line) >= 3 && line[0] == line[1] && line[1] == line[2] {
					quote = line[:3]
				}
				line = line[len(quote):]
				continue
			}
		}
		line = line[1:]
	}
	return quote
}
