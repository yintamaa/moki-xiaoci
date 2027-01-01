package regression

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yintamaa/life-agent/pkg/agentjson"
)

// Read only known test settings. Never serialize their values, credentials,
// a command's full environment, or per-task state (PWD, temp dirs, IDs).
var testSettings = []string{
	"PYTHONPATH", "VIRTUAL_ENV", "PYTEST_ADDOPTS", "PYTEST_DISABLE_PLUGIN_AUTOLOAD", "DJANGO_SETTINGS_MODULE",
	"GOWORK", "GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED",
	"NODE_ENV", "NODE_PATH", "RUSTFLAGS", "TZ", "LANG", "LC_ALL",
	"DENO_DIR", "DENO_NO_UPDATE_CHECK", "NO_COLOR", "PYTHONHASHSEED", "GOMODCACHE",
	"PYTHONDONTWRITEBYTECODE", "PYTHONPYCACHEPREFIX",
}

// Prefer differences in presence, then the local recorder's comparison.
// The combined ID alone can only suggest which settings to check.
func runtimeMismatch(candidate, control Observation) error {
	if candidate.RuntimeID == "" || control.RuntimeID == "" {
		return errors.New("测试环境记录版本不一致，请更新执行节点并在同一版本重新运行候选和旧版测试")
	}
	var changes []string
	for _, key := range testSettings {
		a, b := slices.Contains(candidate.Environment, key), slices.Contains(control.Environment, key)
		if a && !b {
			changes = append(changes, "仅候选设置 "+key)
		} else if b && !a {
			changes = append(changes, "仅旧版设置 "+key)
		}
	}
	if len(changes) != 0 {
		return fmt.Errorf("候选和旧版的测试环境不一致，%s。请在项目测试约定中统一设置后重新核对", strings.Join(changes, "，"))
	}
	var keys, diff []string
	if slices.Contains(control.RuntimeDelta, "program") {
		diff = append(diff, "程序路径")
	}
	for _, key := range testSettings {
		if slices.Contains(candidate.Environment, key) && slices.Contains(control.Environment, key) {
			keys = append(keys, key)
			if slices.Contains(control.RuntimeDelta, key) {
				diff = append(diff, key)
			}
		}
	}
	if len(diff) > 0 {
		return fmt.Errorf("候选和旧版的测试环境不一致。执行节点发现 %s 不同，请统一设置后重新对照，不要填写凭据", strings.Join(diff, "、"))
	}
	check := "实际程序路径"
	if len(keys) > 0 {
		check += "及 " + strings.Join(keys, "、")
	}
	return fmt.Errorf("候选和旧版的测试程序或环境不一致，已记录的变量名相同。无法确定具体差异项，请核对%s，统一测试约定后重新对照", check)
}

// Runtime records which settings were present, plus a single digest of
// their values and the selected executable path. This detects drift, not
// a proof of identical binaries, dependencies or runtime behavior.
func (o *Observation) Runtime(program, dir string, lookup func(string) (string, bool)) {
	o.RuntimeMarks(program, dir, lookup, nil)
}

// RuntimeMarks optionally makes short-lived, keyed comparison marks for
// the recorder on this machine. Mark zero covers the executable. Remaining
// marks correspond to Environment, in order. Do not send them to the Hub.
func (o *Observation) RuntimeMarks(program, dir string, lookup func(string) (string, bool), localKey []byte) []string {
	var marks []string
	mark := func(k, v string) {
		if len(localKey) == 0 {
			return
		}
		m := hmac.New(sha256.New, localKey)
		fmt.Fprintf(m, "%s\x00%s", k, v)
		marks = append(marks, hex.EncodeToString(m.Sum(nil)))
	}
	relative := func(p string) string {
		if filepath.IsAbs(p) {
			if r, err := filepath.Rel(dir, p); err == nil && filepath.IsLocal(r) {
				return r
			}
		}
		return p
	}
	h := sha256.New()
	program = relative(program)
	fmt.Fprintf(h, "1\x00%s\x00", program)
	mark("program", program)
	o.RuntimeDelta = nil
	o.Environment = nil
	for _, key := range testSettings {
		value, set := lookup(key)
		if !set {
			continue
		}
		o.Environment = append(o.Environment, key)
		switch key {
		case "DENO_DIR", "GOMODCACHE", "PYTHONPYCACHEPREFIX":
			value = relative(value)
		case "PYTHONPATH", "NODE_PATH", "VIRTUAL_ENV", "GOWORK":
			// Both isolated checkouts are the same logical project root.
			list := filepath.SplitList(value)
			for i := range list {
				list[i] = relative(list[i])
			}
			value = strings.Join(list, string(filepath.ListSeparator))
		}
		mark(key, value)
		fmt.Fprintf(h, "%s=%s\x00", key, value)
	}
	o.RuntimeID = hex.EncodeToString(h.Sum(nil))
	return marks
}

// ReadObservation rejects ambiguous or incomplete wire data before zero
// values can be interpreted as exit 0 or zero failures. Older workers did
// not include runtime information. Never mix those with a new receipt.
func ReadObservation(data []byte) (Observation, error) {
	var o Observation
	var fields map[string]json.RawMessage
	invalid := errors.New("本次测试记录缺字段、重复或无法识别，请核对节点版本和原任务")
	if agentjson.Decode(string(data), &o) != nil || json.Unmarshal(data, &fields) != nil {
		return Observation{}, invalid
	}
	for _, name := range []string{"args", "exit", "suite", "total", "failed"} {
		if fields[name] == nil {
			return Observation{}, invalid
		}
	}
	if len(o.Args) == 0 || o.Args[0] == "" || o.Total < 0 || o.Failed < 0 || o.Skipped < 0 {
		return Observation{}, invalid
	}
	if fields["test_scope"] != nil {
		if o.Suite != "pytest" && o.Suite != "unittest" && o.Suite != "tap" && o.Suite != "go" {
			return Observation{}, invalid
		}
		switch o.TestScope {
		case scopeMatched, scopeMissing, scopeUnrelated:
			if o.CaseSet == "" || o.TestScope == scopeUnrelated && o.Failed == 0 {
				return Observation{}, invalid
			}
		case scopeUnnamed:
			if o.CaseSet != "" {
				return Observation{}, invalid
			}
		default:
			return Observation{}, invalid
		}
	}
	if fields["case_set"] != nil {
		if id, err := hex.DecodeString(o.CaseSet); err != nil || len(id) != sha256.Size {
			return Observation{}, invalid
		}
	}
	if fields["runtime_id"] != nil || fields["environment"] != nil || fields["runtime_delta"] != nil {
		if id, err := hex.DecodeString(o.RuntimeID); err != nil || len(id) != sha256.Size {
			return Observation{}, invalid
		}
		remaining := testSettings
		for _, k := range o.Environment {
			i := slices.Index(remaining, k)
			if i < 0 {
				return Observation{}, invalid
			}
			remaining = remaining[i+1:]
		}
	}
	if fields["runtime_delta"] != nil {
		if len(o.RuntimeDelta) == 0 {
			return Observation{}, invalid
		}
		remaining := append([]string{"program"}, o.Environment...)
		for _, k := range o.RuntimeDelta {
			i := slices.Index(remaining, k)
			if i < 0 {
				return Observation{}, invalid
			}
			remaining = remaining[i+1:]
		}
	}
	return o, nil
}
