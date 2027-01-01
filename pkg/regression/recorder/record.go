// Package recorder captures test results inside the worker sandbox.
package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/regression"
	"github.com/yintamaa/life-agent/pkg/toolcmd"
)

// A recorder exists only for the duration of one worker turn in its
// authorized checkout. The Hub has no endpoint for launching a command.
type Recorder struct {
	Dir     string
	root    *os.Root
	compare func(*regression.Observation)
}

var name = regexp.MustCompile(`^\.moki-check-[0-9]+$`)
var secret = regexp.MustCompile(`(?i)(?:password|access[_-]?key|secret|token|authorization|credential|private[_-]?key|://)`)

// The request lives in the one-use recording directory. Tests are only
// compared as names. They must never be appended to the command line.
type request struct {
	Expected []string `json:"expected"`
	Tests    []string `json:"tests,omitempty"`
	regression.TestChanges
}

func decodeRequest(data []byte) (request, error) {
	var q request
	// A command dispatched before an in-place update may still use the
	// original array of expected arguments (or null for the first run).
	if len(data) > 0 && (data[0] == '[' || string(data) == "null") {
		if err := json.Unmarshal(data, &q.Expected); err != nil {
			return request{}, err
		}
	} else if err := json.Unmarshal(data, &q); err != nil {
		return request{}, err
	}
	if len(q.Tests) > 100 {
		return request{}, errors.New("本次测试文件清单过长")
	}
	return q, nil
}

func Prepare(workdir string, expected []string, files ...string) (*Recorder, error) {
	dir, err := os.MkdirTemp(workdir, ".moki-check-")
	if err != nil {
		return nil, err
	}
	r := &Recorder{Dir: dir}
	r.root, err = os.OpenRoot(dir)
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	b, err := json.Marshal(request{Expected: expected, Tests: files})
	if err == nil {
		err = r.root.WriteFile("request.json", b, 0600)
	}
	if err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

// RequireGoTests binds the expected cases to this one invocation before
// dispatch. These names are never appended to the command line or receipt.
func (r *Recorder) RequireGoTests(tests regression.GoTests) error {
	return r.RequireTests(regression.TestChanges{GoTests: tests})
}

// RequireTests keeps test names and any source paths in the private request. The list is
// derived from the two commits, never from the editing agent's answer.
func (r *Recorder) RequireTests(tests regression.TestChanges) error {
	if tests.Empty() {
		return nil
	}
	data, err := read(r.root, "request.json")
	if err != nil {
		return err
	}
	q, err := decodeRequest(data)
	if err != nil {
		return err
	}
	q.TestChanges = tests
	b, err := json.Marshal(q)
	if len(b) > requestLimit && len(q.PythonSources) > 0 {
		// Retain the original assertion checks even for an unusually large diff.
		q.PythonSources = nil
		b, err = json.Marshal(q)
	}
	if err != nil || len(b) > requestLimit {
		return errors.New("本次改动的测试清单过长，请拆分后验证")
	}
	return r.root.WriteFile("request.json", b, 0600)
}

func (r *Recorder) Close() error {
	if r.Dir == "" {
		return nil
	}
	_ = r.root.Close()
	dir := r.Dir
	r.Dir = ""
	return os.RemoveAll(dir)
}

func (r *Recorder) Read() (regression.Observation, error) {
	data, err := read(r.root, "result.json")
	o, parseErr := regression.ReadObservation(data)
	if err != nil || parseErr != nil || len(o.RuntimeDelta) != 0 || o.RuntimeID == "" || validate(o.Args) != nil {
		return regression.Observation{}, errors.New("没有取得本次测试命令的有效回执，请用当前节点给出的记录命令运行用例")
	}
	if r.compare != nil {
		r.compare(&o)
	}
	return o, nil
}

const requestLimit = 64 << 10

func read(root *os.Root, file string) ([]byte, error) {
	limit := int64(16384)
	if file == "request.json" {
		// Bounded command, tracked test paths and local case names.
		limit = requestLimit
	}
	info, err := root.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("缺少有效的测试记录")
	}
	return root.ReadFile(file)
}

func validate(args []string) error {
	if len(args) == 0 || args[0] == "" || len(args) > 100 {
		return errors.New("请提供一个测试命令及参数")
	}
	switch strings.ToLower(strings.TrimSuffix(filepath.Base(args[0]), ".exe")) {
	case "sh", "bash", "zsh", "fish", "cmd", "pwsh", "powershell", "env", "sudo", "doas", "su", "git", "echo", "printf", "cat", "true", "false":
		return errors.New("请直接提供项目的本地测试程序和参数，不使用命令解释器")
	}
	joined := strings.Join(args, " ")
	if len(joined) > 2048 || strings.ContainsAny(joined, "\n\r\x00") || secret.MatchString(joined) || slices.Contains(args, "-c") && !slices.Contains(args, "-m") {
		return errors.New("请使用简短、无凭据的测试命令，勿传入内联脚本")
	}
	return nil
}

// Run is a foreground CLI, invoked explicitly by the worker with the full
// argv visible for native approval. It never reads a command from a file,
// starts a shell, modifies permissions, or retries a test. The control must
// supply the exact same argv. The log is bounded and never persisted here.
func Run(ctx context.Context, args []string, output io.Writer) (int, error) {
	if len(args) < 3 || !name.MatchString(args[0]) || args[1] != "--" {
		return 2, errors.New("请在托管测试步骤使用本轮的记录命令")
	}
	dir, argv := args[0], args[2:]
	if err := validate(argv); err != nil {
		return 2, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return 2, errors.New("测试记录目录已失效")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 2, err
	}
	defer root.Close()
	data, err := read(root, "request.json")
	q, parseErr := decodeRequest(data)
	if err != nil || parseErr != nil {
		return 2, errors.New("缺少有效的测试请求")
	}
	if len(q.Expected) > 0 && !slices.Equal(argv, q.Expected) {
		return 2, errors.New("请原样使用候选测试的程序和参数")
	}
	f, err := root.OpenFile("result.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 2, errors.New("本次测试已经启动或无法保存回执，请勿重复执行")
	}
	defer f.Close()
	key := takeLocalKey(root)
	var log capture
	cmd := toolcmd.CommandContext(ctx, argv[0], argv[1:]...)
	lookup := os.LookupEnv
	if len(key) > 0 && len(q.Expected) > 0 {
		if overrides := takePresets(root).missingSettings(); len(overrides) > 0 {
			cmd.Env = cmd.Environ()
			for name, value := range overrides {
				cmd.Env = append(cmd.Env, name+"="+value)
				fmt.Fprintln(output, "Moki · 本次旧版测试进程沿用候选的", name, "预设")
			}
			lookup = func(k string) (string, bool) {
				if value, ok := overrides[k]; ok {
					return value, true
				}
				return os.LookupEnv(k)
			}
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return 2, errors.New("无法确认当前测试目录")
	}
	cmd.Stdout = io.MultiWriter(output, &log)
	cmd.Stderr = cmd.Stdout
	cmd.WaitDelay = 3 * time.Second
	err = cmd.Run()
	if cmd.ProcessState == nil || !cmd.ProcessState.Exited() {
		return 2, fmt.Errorf("测试进程没有正常退出：%w", err)
	}
	code := cmd.ProcessState.ExitCode()
	o := regression.Observation{Exit: code, Interrupted: log.overflow}
	if !log.overflow {
		text := string(log.data)
		if len(q.Expected) > 0 {
			o = q.TestChanges.InspectControl(text, code, q.Tests, wd)
		} else {
			o = q.TestChanges.Inspect(text, code, q.Tests)
		}
	}
	o.Args = argv
	if marks := o.RuntimeMarks(cmd.Path, wd, lookup, key); len(marks) > 0 {
		if len(q.Expected) == 0 && o.Green() {
			candidatePresets().save(root)
		}
		local, _ := json.Marshal(marks)
		_ = root.WriteFile("local.json", local, 0600)
	}
	if err = json.NewEncoder(f).Encode(o); err != nil {
		return 2, err
	}
	fmt.Fprintf(output, "\nMoki · %s\n", o.Summary())
	return code, nil
}

type capture struct {
	data     []byte
	overflow bool
}

func (c *capture) Write(p []byte) (int, error) {
	const limit = 512 << 10
	if c.overflow || len(c.data)+len(p) > limit {
		// Keep streaming to the user. A tail alone could hide earlier
		// failures and named cases behind a plausible-looking summary.
		c.overflow = true
		c.data = nil
	} else {
		c.data = append(c.data, p...)
	}
	return len(p), nil
}
