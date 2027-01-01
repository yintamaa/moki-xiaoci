package recorder

import (
	"os"
	"slices"
)

// Only these built-in presets travel between one-use recorders. No
// arbitrary environment value is stored or sent to the Hub.
var languages = []string{"", "C", "POSIX", "C.UTF-8", "C.utf8", "en_US.UTF-8", "zh_CN.UTF-8", "zh_TW.UTF-8", "zh_HK.UTF-8", "ja_JP.UTF-8", "en_GB.UTF-8"}

const noBytecode = "PYTHONDONTWRITEBYTECODE"

type presets struct{ lang, noPyc byte }

func knownLanguage(s string) byte {
	if i := slices.Index(languages, s); i > 0 {
		return byte(i)
	}
	return 0
}

func candidatePresets() presets {
	p := presets{lang: knownLanguage(os.Getenv("LANG"))}
	if os.Getenv(noBytecode) == "1" {
		p.noPyc = 1
	}
	return p
}

func (p presets) save(root *os.Root) {
	if p != (presets{}) {
		_ = root.WriteFile("presets.id", []byte{p.lang, p.noPyc}, 0600)
	}
}

func takePresets(root *os.Root) presets {
	raw, err := read(root, "presets.id")
	if err != nil || root.Remove("presets.id") != nil || len(raw) != 2 || int(raw[0]) >= len(languages) || raw[1] > 1 {
		return presets{}
	}
	return presets{lang: raw[0], noPyc: raw[1]}
}

// Login shells can select different default languages. The Python flag
// is inherited only when absent. Preserve custom and explicit empty values.
// Missing or stale evidence is still checked by the runtime comparison.
func (p presets) missingSettings() map[string]string {
	env := make(map[string]string)
	if p.lang != 0 {
		if current, set := os.LookupEnv("LANG"); !set || knownLanguage(current) != 0 && current != languages[p.lang] {
			env["LANG"] = languages[p.lang]
		}
	}
	if _, set := os.LookupEnv(noBytecode); !set && p.noPyc == 1 {
		env[noBytecode] = "1"
	}
	return env
}
