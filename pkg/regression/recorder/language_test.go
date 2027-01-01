package recorder

import (
	"bytes"
	"encoding/json"
	"github.com/yintamaa/life-agent/pkg/regression"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPairInheritsStandardLanguageInChildOnly(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("POSIX script")
	}
	t.Chdir(t.TempDir())
	cases := []struct {
		name, first, next, seen string
		match                   bool
	}{
		{"different", "C", "en_US.UTF-8", "C", true}, {"absent", "zh_CN.UTF-8", "", "zh_CN.UTF-8", true},
		{"same", "en_US.UTF-8", "en_US.UTF-8", "en_US.UTF-8", true},
		{"unrecognized", "not-a-public-setting", "C", "C", false}, {"protect-custom", "C", "existing-custom", "existing-custom", false},
		{"other-job", "zh_CN.UTF-8", "C", "C", false}, {"other-version", "en_US.UTF-8", "C", "C", false},
		{"expired", "zh_CN.UTF-8", "C", "C", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c Comparisons
			run := func(v, job, base string) regression.Observation {
				t.Helper()
				t.Setenv("LANG", v)
				if v == "" {
					if err := os.Unsetenv("LANG"); err != nil {
						t.Fatal(err)
					}
				}
				cmd := []string{"./cases"}
				var expected []string
				summary := "1 passed"
				code := "0"
				if base != "" {
					expected = cmd
					summary = "1 failed"
					code = "1"
				}
				if err := os.WriteFile("cases", []byte("#!/bin/sh\nprintf '%s' \"$LANG\" > seen\nprintf '"+summary+" in 0.01s\\n'\nexit "+code+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
				r, err := c.Prepare(".", expected, job, base)
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				var output bytes.Buffer
				if _, err := Run(t.Context(), []string{filepath.Base(r.Dir), "--", cmd[0]}, &output); err != nil {
					t.Fatal(err)
				}
				o, err := r.Read()
				if err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(o)
				if strings.Contains(output.String(), tc.first+" ") || strings.Contains(string(data), `"`+tc.first+`"`) {
					t.Fatal("setting serialized")
				}
				if os.Getenv("LANG") != v {
					t.Fatal("parent changed")
				}
				return o
			}
			a := run(tc.first, "A", "")
			if value, err := os.ReadFile("seen"); err != nil || string(value) != tc.first {
				t.Fatal("candidate did not run in its chosen language", err)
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
