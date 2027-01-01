package regression

import (
	"bufio"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// GoTests maps import paths to changed top-level test functions. It lives in
// the one-use local request only. No test source is passed to the runner.
type GoTests map[string][]string

func testBodies(src string) (map[string]string, error) {
	funcs := make(map[string]string)
	if src == "" {
		return funcs, nil
	}
	pos := token.NewFileSet()
	file, err := parser.ParseFile(pos, "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, errors.New("无法解析改动的 Go 测试文件，请检查语法")
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil {
			continue
		}
		name := fn.Name.Name
		rest, ok := strings.CutPrefix(name, "Test")
		r, _ := utf8.DecodeRuneInString(rest)
		if !ok || unicode.IsLower(r) {
			continue
		}
		// TestMain(*testing.M) is the harness. The same name with *T
		// is an ordinary test, even when testing is imported with an alias.
		if name == "TestMain" && fn.Type.Params.NumFields() == 1 {
			if p, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr); ok {
				switch t := p.X.(type) {
				case *ast.Ident:
					if t.Name == "M" {
						continue
					}
				case *ast.SelectorExpr:
					if t.Sel.Name == "M" {
						continue
					}
				}
			}
		}
		// Actual offsets, even when the file contains //line directives.
		f := pos.File(fn.Pos())
		funcs[name] = src[f.Offset(fn.Pos()):f.Offset(fn.End())]
	}
	return funcs, nil
}

// Resolve the closest go.mod in the checkout. A name alone is ambiguous
// across packages. This examines source only and never runs project tools.
func goPackage(repo fs.FS, file string) (string, error) {
	dir := path.Dir(file)
	for prefix := dir; ; prefix = path.Dir(prefix) {
		fileName := path.Join(prefix, "go.mod")
		info, err := fs.Stat(repo, fileName)
		if errors.Is(err, fs.ErrNotExist) && prefix != "." {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			break
		}
		mod, err := repo.Open(fileName)
		if err != nil {
			break
		}
		defer mod.Close()
		lines := bufio.NewScanner(io.LimitReader(mod, 1<<20))
		for lines.Scan() {
			fields := strings.Fields(lines.Text())
			if len(fields) < 2 || fields[0] != "module" {
				continue
			}
			module := strings.Trim(fields[1], "\"")
			if !fs.ValidPath(module) || module == "." {
				break
			}
			if dir == prefix {
				return module, nil
			}
			return path.Join(module, strings.TrimPrefix(dir, prefix+"/")), nil
		}
		break
	}
	return "", errors.New("无法确定改动的 Go 测试所属的包，请核对隔离副本中的 go.mod")
}

// Add compares the two committed test blobs, ignoring helpers and imports.
// repo must be rooted at the candidate, including in a control run.
func (g GoTests) Add(repo fs.FS, file, old, current string) error {
	if g == nil || repo == nil || !fs.ValidPath(file) || strings.Contains(file, "\\") || !strings.HasSuffix(file, "_test.go") {
		return errors.New("Go 测试路径无效")
	}
	before, err := testBodies(old)
	if err != nil {
		return err
	}
	after, err := testBodies(current)
	if err != nil {
		return err
	}
	var changed []string
	for name, body := range after {
		if before[name] != body {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	pkg, err := goPackage(repo, file)
	if err != nil {
		return err
	}
	g[pkg] = append(g[pkg], changed...)
	slices.Sort(g[pkg])
	return nil
}

var packageEnd = regexp.MustCompile(`(?m)^(?:ok|FAIL)[ \t]+([^ \t\n]+)[ \t]+[0-9.]+s[ \t]*(?:[^\n]*)$`)

// Check requires every edited top-level case to run in its own package.
// A passing sibling or a failure elsewhere cannot stand in. Nested subtest
// coverage and the meaning of an assertion still need independent review.
func (g GoTests) Check(o *Observation, output string) {
	if len(g) == 0 || o.ScopeError() != nil {
		return
	}
	if o.CaseSet == "" {
		o.TestScope = scopeUnnamed
		return
	}
	o.TestScope = scopeMissing
	if o.Suite != "go" {
		return
	}
	text := strings.ReplaceAll(ansi.ReplaceAllString(output, ""), "\r", "")
	type test struct{ pkg, name string }
	required := map[test]bool{}
	for pkg, names := range g {
		for _, name := range names {
			required[test{pkg, name}] = true
		}
	}
	if len(required) == 0 {
		return
	}
	failed := false
	start := 0
	for _, end := range packageEnd.FindAllStringSubmatchIndex(text, -1) {
		pkg := text[end[2]:end[3]]
		for _, m := range goTests.FindAllStringSubmatch(text[start:end[0]], -1) {
			if m[1] == "SKIP" {
				continue
			}
			id := test{pkg, m[2]}
			if _, ok := required[id]; ok {
				delete(required, id)
				failed = failed || m[1] == "FAIL"
			}
		}
		start = end[1]
	}
	if len(required) != 0 {
		return
	}
	o.TestScope = scopeMatched
	if o.Failed > 0 && !failed {
		o.TestScope = scopeUnrelated
	}
}
