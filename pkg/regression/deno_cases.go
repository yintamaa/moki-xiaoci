package regression

import (
	"path"
	"regexp"
	"strings"
	"text/scanner"
)

func denoPath(file string) bool {
	switch path.Ext(file) {
	case ".ts", ".js", ".mts", ".mjs", ".cts", ".cjs", ".tsx", ".jsx":
		return true
	}
	return false
}

// Only plain, directly registered literal names map unambiguously to Deno's
// flat TAP stream. Keep dynamic tables and wrappers at file scope.
var denoLiteral = regexp.MustCompile(`^Deno\.test\(\s*(?:"([^"\\\r\n]+)"|'([^'\\\r\n]+)')\s*,`)

// Use a lexical scanner so comments, quoted fixtures and nested calls
// do not become test declarations. This does not execute project code.
func denoDefinitions(src string) map[string]string {
	tests := map[string]string{}
	var s scanner.Scanner
	s.Init(strings.NewReader(src))
	s.Mode = scanner.ScanIdents | scanner.ScanStrings | scanner.ScanChars | scanner.ScanRawStrings | scanner.ScanComments | scanner.SkipComments
	// A JS single-quoted string is not a Go rune literal.
	s.Error = func(*scanner.Scanner, string) {}
	var name string
	var depth, start int
	for tok := s.Scan(); tok != scanner.EOF; tok = s.Scan() {
		switch tok {
		case scanner.Ident:
			if depth == 0 && s.TokenText() == "Deno" {
				line := src[strings.LastIndexByte(src[:s.Offset], '\n')+1 : s.Offset]
				if strings.TrimSpace(line) != "" {
					continue
				}
				if m := denoLiteral.FindStringSubmatch(src[s.Offset:]); m != nil {
					name, start = m[1]+m[2], s.Offset
				}
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return nil
			}
			depth--
			if depth == 0 && name != "" {
				if _, exists := tests[name]; exists {
					tests[name] = ""
				} else if tok == ')' {
					tests[name] = src[start : s.Offset+1]
				}
				name = ""
			}
		}
	}
	if depth != 0 {
		return nil
	}
	return tests
}
