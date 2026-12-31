package agentjson

import (
	"fmt"
	"strings"
)

// Block accepts exactly one complete command block at a line boundary.
// Text around it is fine. A quoted example inside another fence, or three
// backticks in a JSON string, must never start or end a command.
func Block(text, label string) (body string, start, end int, found bool, err error) {
	var fence string
	heading := "```" + label
	offset, content := 0, 0
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if fence != "" {
			if line == fence {
				if content != 0 {
					body = text[content:offset]
					end = offset + len(raw)
					content = 0
				}
				fence = ""
			}
		} else if line == heading {
			if found {
				return "", 0, 0, true, fmt.Errorf("%s 只能有一个动作块，请确认后一次输出", label)
			}
			found, start, content, fence = true, offset, offset+len(raw)+1, "```"
		} else if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
		}
		offset += len(raw) + 1
	}
	if content != 0 {
		return "", 0, 0, true, fmt.Errorf("%s 未闭合，请补齐完整内容和结束标记", label)
	}
	return
}
