package regression

import (
	"errors"
	"path"
	"strings"
)

// A named run can agree with itself across both revisions and still be
// testing the wrong files. Only attach a verdict, never the filenames,
// parameters or individual outcomes. Empty is a legacy or unsupported report.
const (
	scopeMatched   = "matched"
	scopeMissing   = "missing"
	scopeUnrelated = "unrelated"
	scopeUnnamed   = "unnamed"
)

func (o Observation) ScopeError() error {
	switch o.TestScope {
	case "", scopeMatched:
		return nil
	case scopeMissing:
		return errors.New("本轮有改动的测试文件或用例没有执行。请核对选中的文件、过滤条件和跳过项，再重测当前版本")
	case scopeUnrelated:
		return errors.New("失败只来自其他文件或未改动的用例，无法确认改动的测试能检出问题。请核对失败原因并补充有效断言")
	case scopeUnnamed:
		return errors.New("缺少可核对改动文件的用例明细。请保留文件和用例名后重测，Go 在模块内按包使用 go test -count=1 -v，pytest 用 -v，unittest 用 -v，Django 用 --verbosity=2")
	default:
		return errors.New("无法识别本次测试文件的执行记录")
	}
}

// Helpers, data files and conftest.py need not declare tests. Conventional
// test files must each run. A custom name (e.g. testing/python/fixtures.py)
// may provide evidence when the runner explicitly lists tests there.
type fileScope struct {
	targets     map[string]bool
	methods     map[string]map[string]bool
	ran, failed bool
}

func changedTests(files []string, suite string) fileScope {
	s := fileScope{targets: make(map[string]bool)}
	for _, f := range files {
		base := path.Base(f)
		ext := path.Ext(f)
		name := strings.TrimSuffix(base, ext)
		required := false
		switch suite {
		case "pytest", "unittest":
			if ext != ".py" || name == "conftest" || name == "__init__" {
				continue
			}
			required = name == "test" || name == "tests" || strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test")
		case "tap":
			switch ext {
			case ".ts", ".js", ".mts", ".mjs", ".cts", ".cjs", ".tsx", ".jsx":
				required = name == "test" || strings.HasSuffix(name, "_test") || strings.HasSuffix(name, ".test")
			default:
				continue
			}
		}
		s.targets[f] = required
	}
	return s
}

// A named method, when known, is stronger than a matching filename.
func pythonScope(files []string, suite string, edits PythonTests) fileScope {
	s := changedTests(files, suite)
	for file, names := range edits {
		if len(names) == 0 {
			continue
		}
		if s.methods == nil {
			s.methods = make(map[string]map[string]bool)
		}
		s.targets[file] = true
		s.methods[file] = make(map[string]bool, len(names))
		for _, name := range names {
			s.methods[file][name] = true
		}
	}
	return s
}

func (s *fileScope) unit(name string, skipped, failed bool) {
	file, method := unitName(name)
	// Django usually places the tests/ directory on the import path.
	if _, ok := s.targets[file]; !ok {
		file = "tests/" + file
	}
	s.record(file, method, skipped, failed)
}

func (s *fileScope) record(file, name string, skipped, failed bool) {
	file = strings.TrimPrefix(strings.ReplaceAll(file, "\\", "/"), "./")
	if _, ok := s.targets[file]; !ok {
		return
	}
	if skipped {
		return
	}
	methods := s.methods[file]
	if len(methods) > 0 {
		if _, edited := methods[name]; !edited {
			return
		}
		methods[name] = false
	}
	s.targets[file] = false
	s.ran = true
	if failed && (len(s.methods) == 0 || len(methods) > 0) {
		s.failed = true
	}
}

func (s fileScope) verdict(o Observation) string {
	for _, required := range s.targets {
		if required {
			if o.CaseSet == "" {
				return scopeUnnamed
			}
			return scopeMissing
		}
	}
	for _, methods := range s.methods {
		for _, pending := range methods {
			if pending {
				return scopeMissing
			}
		}
	}
	if !s.ran {
		return ""
	}
	if o.Failed > 0 && !s.failed {
		return scopeUnrelated
	}
	return scopeMatched
}

// The default TestCase id is module.Class.method. Some runners omit
// the final .method. Only strip the exact method preceding the id.
func unitName(name string) (string, string) {
	method, id, ok := strings.Cut(name, " (")
	if !ok {
		return "", ""
	}
	id, _, ok = strings.Cut(id, ")")
	if !ok {
		return "", ""
	}
	id = strings.TrimSuffix(id, "."+method)
	end := strings.LastIndexByte(id, '.')
	if end <= 0 {
		return "", ""
	}
	return strings.ReplaceAll(id[:end], ".", "/") + ".py", id[end+1:] + "." + method
}
