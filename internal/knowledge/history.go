package knowledge

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yintamaa/life-agent/pkg/memory"
)

// GitHistory is an explicit per-source choice. Existing subscriptions only
// read HEAD. Never ingest authors, email addresses, diffs or commit bodies.
const GitHistory = "git_history"

var (
	repair   = regexp.MustCompile(`(?i)\b(fix(?:ed|es)?|regression|avoid|prevent|correct(?:ed)?|handle(?:d)?|restore(?:d)?|revert(?:ed)?|bug(?:fix)?|crash|wrong|broken|overflow|error)\b|修复|纠正|回归|异常|崩溃|避免|修正|回滚`)
	commitID = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
)

func recentChanges(ctx context.Context, dir, version string, tracked map[string]string) ([]Document, error) {
	raw, err := output(git(ctx, dir, "log", "-z", "--format=%x00%H%x00%cs%x00%s", "--name-only", "--min-parents=1", "--no-merges", "--no-renames", "--no-ext-diff", "--no-textconv", "-n", "100", version, "--"), 4<<20)
	if err != nil {
		return nil, errors.New("无法读取近期修改记录，请核对仓库或关闭修复记录同步")
	}
	var docs []Document
	for _, entry := range strings.Split(strings.TrimPrefix(string(raw), "\x00"), "\x00\x00") {
		f := strings.Split(strings.TrimSuffix(entry, "\x00"), "\x00")
		if len(f) < 5 || len(f) > 43 || !commitID.MatchString(f[0]) {
			continue
		}
		id, date, title := f[0][:12], f[1], strings.TrimSpace(f[2])
		if len(title) > 360 || !utf8.ValidString(title) || strings.ContainsAny(title, "\n\r\t@<>") || strings.Contains(title, "://") || !memory.EligibleSource(title) {
			continue
		}
		isFix := repair.MatchString(title)
		var src, tests []string
		for _, file := range f[3:] {
			file = strings.TrimPrefix(file, "\n")
			if strings.Contains(file, ".bugfix.") {
				isFix = true
			}
			// Only paths in the current, filtered index. A long directory
			// path is not a free-text title or credential.
			switch tracked[file] {
			case "source":
				src = append(src, file)
			case "test":
				tests = append(tests, file)
			}
		}
		// Co-change is a useful lead, not evidence of causality or a test pass.
		if len(src) == 0 || len(tests) == 0 {
			continue
		}
		label := "实现与测试同改"
		if isFix {
			label = "历史修复"
		}
		body := fmt.Sprintf("%s · %s · %s\n%s\n涉及实现：%s\n同次修改的测试：%s\n只说明这些文件一起改过，需核对当前实现和回归范围。", label, date, id, title, historyPaths(src), historyPaths(tests))
		docs = append(docs, Document{Path: "(history)/" + id, Title: label + " · " + title, Text: body})
	}
	return docs, nil
}

// A fixed file count loses short, relevant paths in cross-cutting changes.
// Keep paths intact and mark omissions without crowding out the other list.
func historyPaths(paths []string) string {
	var selected []string
	remaining := 200
	for _, p := range paths {
		cost := utf8.RuneCountInString(p) + 1
		if remaining >= cost || len(selected) == 0 {
			selected = append(selected, p)
			remaining -= cost
		}
	}
	if len(selected) < len(paths) {
		return fmt.Sprintf("%s（共 %d 个文件）", strings.Join(selected, "、"), len(paths))
	}
	return strings.Join(selected, "、")
}
