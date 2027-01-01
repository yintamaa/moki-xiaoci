package recorder

import (
	"os"
	"slices"
)

// Login and non-login shells may choose different default languages.
// Only these built-in profiles may travel between the two one-use local
// recorders. Never store an arbitrary value or send a profile to the Hub.
// Zero means the caller's environment is authoritative.
var languages = []string{"", "C", "POSIX", "C.UTF-8", "C.utf8", "en_US.UTF-8", "zh_CN.UTF-8", "zh_TW.UTF-8", "zh_HK.UTF-8", "ja_JP.UTF-8", "en_GB.UTF-8"}

func knownLanguage(s string) byte {
	if i := slices.Index(languages, s); i > 0 {
		return byte(i)
	}
	return 0
}

func saveLanguage(root *os.Root, id byte) {
	if id > 0 && int(id) < len(languages) {
		_ = root.WriteFile("language.id", []byte{id}, 0600)
	}
}

func takeLanguage(root *os.Root) byte {
	raw, err := read(root, "language.id")
	if err != nil || root.Remove("language.id") != nil || len(raw) != 1 || int(raw[0]) >= len(languages) {
		return 0
	}
	return raw[0]
}

// Leave custom values (including an explicit empty setting) unchanged.
// Missing or stale evidence is still checked by the runtime comparison.
func restoreLanguage(root *os.Root) string {
	id := takeLanguage(root)
	if id == 0 {
		return ""
	}
	current, set := os.LookupEnv("LANG")
	if set && (knownLanguage(current) == 0 || current == languages[id]) {
		return ""
	}
	return languages[id]
}
