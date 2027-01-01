package recorder

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/pkg/regression"
)

type presetCase struct {
	name, first, next, seen string
	match                   bool
}

func TestPairInheritsStandardLanguageInChildOnly(t *testing.T) {
	checkPresets(t, "LANG", []presetCase{
		{"different", "C", "en_US.UTF-8", "C", true},
		{"absent", "zh_CN.UTF-8", "-", "zh_CN.UTF-8", true},
		{"explicit-empty", "C", "", "", false},
		{"same", "en_US.UTF-8", "en_US.UTF-8", "en_US.UTF-8", true},
		{"unrecognized", "not-a-public-setting", "C", "C", false},
		{"protect-custom", "C", "existing-custom", "existing-custom", false},
		{"other-job", "zh_CN.UTF-8", "C", "C", false},
		{"other-version", "en_US.UTF-8", "C", "C", false},
		{"expired", "zh_CN.UTF-8", "C", "C", false},
	})
}

func TestNoBytecodeOnlyWhenSetByThisCandidateAndMissing(t *testing.T) {
	checkPresets(t, noBytecode, []presetCase{
		{"inherit", "1", "-", "1", true},
		{"same", "1", "1", "1", true},
		{"skip-custom", "custom", "-", "-", false},
		{"custom-in-control", "1", "existing", "existing", false},
		{"keep-empty", "1", "", "", false},
		{"keep-new", "-", "1", "1", false},
		{"never-set", "-", "-", "-", true},
		{"other-job", "1", "-", "-", false},
		{"other-version", "1", "-", "-", false},
		{"other-argv", "1", "-", "-", false},
		{"expired", "1", "-", "-", false},
	})
}

// "-" represents an absent variable, distinct from an explicit empty value.
func checkPresets(t *testing.T, name string, cases []presetCase) {
	t.Helper()
	if os.PathSeparator != '/' {
		t.Skip("POSIX script")
	}
	t.Chdir(t.TempDir())
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c Comparisons
			run := func(v, job, base string) regression.Observation {
				t.Helper()
				t.Setenv(name, v)
				if v == "-" {
					if err := os.Unsetenv(name); err != nil {
						t.Fatal(err)
					}
				}
				cmd := []string{"./cases"}
				var expected []string
				summary := "1 passed"
				code := "0"
				if base != "" {
					if tc.name == "other-argv" {
						cmd = append(cmd, "different")
					}
					expected = cmd
					summary = "1 failed"
					code = "1"
				}
				if err := os.WriteFile("cases", []byte("#!/bin/sh\nprintf '%s' \"${"+name+"--}\" > seen\nprintf '"+summary+" in 0.01s\\n'\nexit "+code+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
				r, err := c.Prepare(".", expected, job, base)
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				var output bytes.Buffer
				if _, err := Run(t.Context(), append([]string{filepath.Base(r.Dir), "--"}, cmd...), &output); err != nil {
					t.Fatal(err)
				}
				o, err := r.Read()
				if err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(o)
				// The suite itself reports one case, which is also the Python
				// preset's literal value. Check the recorder message separately.
				log := strings.TrimSuffix(output.String(), "\nMoki · "+o.Summary()+"\n")
				log = strings.TrimSuffix(log, summary+" in 0.01s\n")
				literal := tc.first != "" && tc.first != "-"
				if strings.Contains(log, name+"=") || literal &&
					(strings.Contains(log, tc.first+" ") || strings.Contains(string(data), `"`+tc.first+`"`)) {
					t.Fatal("setting serialized")
				}
				if got, set := os.LookupEnv(name); set != (v != "-") || set && got != v {
					t.Fatal("parent changed")
				}
				return o
			}
			a := run(tc.first, "A", "")
			if value, err := os.ReadFile("seen"); err != nil || string(value) != tc.first {
				t.Fatal("candidate did not run in its chosen environment", err)
			}
			base, job := a.RuntimeID, "A"
			switch tc.name {
			case "other-job":
				job = "B"
			case "other-version":
				base = strings.Repeat("1", 64)
			case "expired":
				v := c.recent[job]
				v.at = time.Now().Add(-time.Hour)
				c.recent[job] = v
			}
			b := run(tc.next, job, base)
			if value, err := os.ReadFile("seen"); err != nil || string(value) != tc.seen {
				t.Error("child did not see expected setting", err)
			}
			if (regression.Compare(a, b) == nil) != tc.match {
				t.Error("environment comparison did not reflect actual process", tc.name)
			}
		})
	}
}
