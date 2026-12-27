package agent

import (
	"strings"
	"testing"
)

const localSettings = `<dictionary> {
  ExceptionsList : <array> {
    0 : localhost
    1 : *.local
    2 : 192.0.2.0/24
    3 : 2001:db8::/32
    4 : ::1
  }
  HTTPSEnable : 1
  HTTPSPort : 8765
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
}
`

func TestChatSystemProxy(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1"} {
		proxy, noProxy := chatSystemProxy(strings.Replace(localSettings, "127.0.0.1", host, 1))
		if host == "::1" {
			host = "[::1]"
		}
		if proxy != "http://"+host+":8765" || noProxy != "localhost,127.0.0.1,::1,.local,192.0.2.0/24,2001:db8::/32" {
			t.Fatal(proxy, noProxy)
		}
	}
	for _, test := range [][2]string{
		{"HTTPSEnable : 1", "HTTPSEnable : 0"},
		{"HTTPSPort : 8765", "HTTPSPort : 8765\n  HTTPSPort : 4321"},
		{"8765", "-1"}, {"8765", "65536"}, {"8765", "0"},
		{"127.0.0.1", "proxy.example"}, {"127.0.0.1", "192.0.2.5"}, {"127.0.0.1", "name@127.0.0.1"},
		{"SOCKSEnable", "ProxyAutoConfigEnable"}, {"SOCKSEnable", "ProxyAutoDiscoveryEnable"},
		{"SOCKSEnable", "ExcludeSimpleHostnames"}, {"SOCKSEnable", "__SCOPED__"},
		{"*.local", "*.example.org"}, {"*.local", "1.*"}, {"*.local", "localhost,*.net"},
		{"*.local", "::1%abc"}, {"<array>", "<dictionary>"}, {"  }", ""}, {"HTTPSEnable :", "HTTPSEnable"},
	} {
		got, skip := chatSystemProxy(strings.Replace(localSettings, test[0], test[1], 1))
		if got != "" || skip != "" {
			t.Error("unexpected proxy for", test)
		}
	}
}

func TestChatProxyHonorsExplicitChoices(t *testing.T) {
	for _, key := range []string{"http_proxy", "https_proxy", "ALL_PROXY", "All_Proxy", "no_proxy", "NO_PROXY", "OPENAI_BASE_URL"} {
		for _, value := range []string{"", "existing"} {
			if !hasProxyChoice([]string{"LANG=en", key + "=" + value}) {
				t.Fatal(key)
			}
		}
	}
	if hasProxyChoice([]string{"LANG=en", "MY_HTTP_PROXY=no"}) {
		t.Fatal("not a proxy choice")
	}
	for _, output := range []string{"", "system_proxy_fallback stable false", "other_feature stable true", "xsystem_proxy_fallback stable true"} {
		if systemProxyEnabled(output) {
			t.Fatalf("must not override: %q", output)
		}
	}
	if !systemProxyEnabled("other stable false\nsystem_proxy_fallback    stable    true\nmore stable false") {
		t.Fatal("expected the explicit feature")
	}
}
