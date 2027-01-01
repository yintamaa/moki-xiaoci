package recorder

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/yintamaa/life-agent/pkg/regression"
)

// Comparisons lives only on the execution node. The normal receipt's
// combined runtime ID remains authoritative, even after restart or eviction.
// A random key per candidate makes the temporary marks unlinkable across jobs.
type Comparisons struct {
	mu     sync.Mutex
	recent map[string]sample
}

type sample struct {
	at           time.Time
	key          []byte
	runtime      string
	names, marks []string
	argv         []string
	profile      presets
}

// Prepare uses the same foreground command and one-use recorder. For a
// control, base must identify the candidate receipt selected by the Hub.
func (c *Comparisons) Prepare(dir string, expected []string, job, base string, files ...string) (*Recorder, error) {
	r, err := Prepare(dir, expected, files...)
	if err != nil || job == "" {
		return r, err
	}
	c.mu.Lock()
	for id, v := range c.recent {
		if time.Since(v.at) > time.Hour {
			delete(c.recent, id)
		}
	}
	prior := c.recent[job]
	c.mu.Unlock()
	if len(expected) > 0 {
		if base == "" || prior.runtime != base {
			return r, nil
		}
	} else {
		prior = sample{key: make([]byte, 32)}
		rand.Read(prior.key)
	}
	if err := r.root.WriteFile("local.key", prior.key, 0600); err != nil {
		return r, nil
	}
	if len(expected) > 0 && slices.Equal(prior.argv, expected) {
		prior.profile.save(r.root)
	}
	r.compare = func(o *regression.Observation) {
		b, err := read(r.root, "local.json")
		var marks []string
		if err != nil || json.Unmarshal(b, &marks) != nil || len(marks) != 1+len(o.Environment) {
			return
		}
		for _, mark := range marks {
			if len(mark) != 64 {
				return
			}
		}
		if len(expected) == 0 {
			profile := takePresets(r.root)
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.recent == nil {
				c.recent = make(map[string]sample)
			}
			if _, ok := c.recent[job]; !ok && len(c.recent) >= 32 {
				oldest := ""
				for k, v := range c.recent {
					if oldest == "" || v.at.Before(c.recent[oldest].at) {
						oldest = k
					}
				}
				delete(c.recent, oldest)
			}
			c.recent[job] = sample{
				at: time.Now(), key: prior.key, runtime: o.RuntimeID,
				names: slices.Clone(o.Environment), marks: marks,
				argv: slices.Clone(o.Args), profile: profile,
			}
			return
		}
		if prior.runtime == o.RuntimeID {
			c.mu.Lock()
			if v := c.recent[job]; v.at == prior.at {
				delete(c.recent, job)
			}
			c.mu.Unlock()
			return
		}
		if !slices.Equal(prior.names, o.Environment) {
			return
		}
		for i, m := range marks {
			if m != prior.marks[i] {
				label := "program"
				if i > 0 {
					label = o.Environment[i-1]
				}
				o.RuntimeDelta = append(o.RuntimeDelta, label)
			}
		}
	}
	return r, nil
}

// Take the one-use diagnostic key out of the private recorder directory
// before starting the test. No key or individual marks travel with a receipt.
func takeLocalKey(root *os.Root) []byte {
	b, err := read(root, "local.key")
	if err != nil || len(b) != 32 || root.Remove("local.key") != nil {
		return nil
	}
	return b
}
