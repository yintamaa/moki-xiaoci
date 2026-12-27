package pairing

import (
	"regexp"
	"strings"
)

// WorkspaceLabel shortens a system-supplied computer name for a switcher.
// Never pass user labels here or use the result for discovery or routing.
func WorkspaceLabel(host string) string {
	return hostLabel(host, true)
}

func hostLabel(host string, allowHostname bool) string {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if strings.HasSuffix(strings.ToLower(host), ".local") {
		host = host[:len(host)-len(".local")]
	}
	if part := macSuffix.FindStringSubmatch(host); part != nil {
		key := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(part[1]))
		name := macModels[key]
		if part[2] != "" {
			name += " " + part[2]
		}
		return name
	}
	if allowHostname {
		return DisplayName(host)
	}
	return ""
}

// ComputerLabel is presentation only. Keep deliberately named executors.
// A generated registration ID can use a generic model name, without
// broadcasting a personal hostname to the other computers.
func ComputerLabel(registration, display, host string) string {
	if label := DisplayName(display); label != "" {
		return label
	}
	if registration != "local" && !strings.HasPrefix(registration, "node-") {
		return DisplayName(registration)
	}
	return hostLabel(host, false)
}

var macSuffix = regexp.MustCompile(`(?i)(?:^|[- ]|de|的)(macbook(?:[- ]?(?:air|pro))?|mac[- ]?(?:studio|mini|pro)|imac(?:[- ]?pro)?)(?:-([0-9]{1,3}))?$`)
var macModels = map[string]string{
	"macbook": "MacBook", "macbookair": "MacBook Air", "macbookpro": "MacBook Pro",
	"macstudio": "Mac Studio", "macmini": "Mac mini", "macpro": "Mac Pro", "imac": "iMac", "imacpro": "iMac Pro",
}
