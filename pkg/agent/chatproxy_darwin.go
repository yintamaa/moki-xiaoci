package agent

import (
	"context"
	"net"
	"net/netip"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Some macOS launchers omit the shell's proxy variables. Codex can then
// report several retries before the first reply, despite system proxy
// fallback being enabled. Mirror only a simple existing loopback proxy into
// the Codex child. Keep explicit environment choices and the parent intact.
func inheritChatProxy(ctx context.Context, cmd *exec.Cmd) {
	if cmd.Err != nil || filepath.Base(cmd.Path) != "codex" || hasProxyChoice(cmd.Env) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	settings, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return
	}
	proxy, bypass := chatSystemProxy(string(settings))
	if proxy == "" {
		return
	}
	// Respect Codex's own switch. Unknown or older CLIs keep their defaults.
	features := exec.CommandContext(ctx, cmd.Path, "features", "list")
	features.Dir, features.Env = cmd.Dir, cmd.Env
	output, err := features.Output()
	if err != nil {
		return
	}
	if systemProxyEnabled(string(output)) {
		cmd.Env = append(cmd.Env, "HTTPS_PROXY="+proxy, "NO_PROXY="+bypass)
	}
}

func systemProxyEnabled(output string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "system_proxy_fallback" {
			return fields[len(fields)-1] == "true"
		}
	}
	return false
}

func hasProxyChoice(env []string) bool {
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", "OPENAI_BASE_URL":
			return true
		}
	}
	return false
}

// Only accept the flat scutil output. An unrepresentable exception, an
// automatic configuration or per-interface settings must not be flattened.
func chatSystemProxy(settings string) (string, string) {
	settings, start := strings.CutPrefix(strings.TrimSpace(settings), "<dictionary> {\n")
	settings, end := strings.CutSuffix(settings, "\n}")
	if !start || !end {
		return "", ""
	}
	var host, port string
	var on, inList bool
	seen := make(map[string]bool)
	bypass := []string{"localhost", "127.0.0.1", "::1"}
	for line := range strings.SplitSeq(settings, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if inList && line == "}" {
			inList = false
			continue
		}
		key, value, ok := strings.Cut(line, " : ")
		if !ok {
			return "", ""
		}
		if inList {
			if _, err := strconv.ParseUint(key, 10, 16); err != nil || strings.ContainsAny(value, "%,") {
				return "", ""
			}
			switch value {
			case "localhost", "127.0.0.1", "::1":
				continue
			case "*.local":
				value = ".local"
			default:
				if _, err := netip.ParsePrefix(value); err != nil {
					if _, err := netip.ParseAddr(value); err != nil {
						return "", ""
					}
				}
			}
			bypass = append(bypass, value)
			continue
		}
		if seen[key] {
			return "", ""
		}
		seen[key] = true
		switch key {
		case "ExceptionsList":
			if value != "<array> {" {
				return "", ""
			}
			inList = true
		case "HTTPSEnable":
			on = value == "1"
		case "HTTPSProxy":
			host = value
		case "HTTPSPort":
			port = value
		case "ProxyAutoConfigEnable", "ProxyAutoDiscoveryEnable", "ExcludeSimpleHostnames":
			if value != "0" {
				return "", ""
			}
		default:
			if strings.Contains(value, "{") || strings.HasPrefix(key, "__") {
				return "", ""
			}
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if !on || inList || err != nil || n == 0 || (host != "127.0.0.1" && host != "::1") {
		return "", ""
	}
	return "http://" + net.JoinHostPort(host, port), strings.Join(bypass, ",")
}
