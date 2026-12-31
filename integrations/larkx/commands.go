// Package larkx embeds the Moki connector add-on for the audited Python
// launchers. It never modifies an installation or starts a second connector.
package larkx

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

//go:embed owner_commands.py
var addOn string

// Command wraps only the upstream Python entry points. A distribution with a
// different runtime still starts normally and may implement the same methods.
func Command(path string) *exec.Cmd {
	if filepath.Base(path) != "larkx" || filepath.Base(filepath.Dir(path)) != "bin" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8192))
	if err != nil {
		return nil
	}
	switch fmt.Sprintf("%x", sha256.Sum256(b)) {
	case "2b9ec5c5341d88840fb577ff6dbae18381d6bcda7e96efdb5c55759adaf00b6a",
		"bb3869f01608ad1368200ce61693d034f552866cad4afb22fb6bade31ccf0609":
		return exec.Command("python3", "-B", "-c", addOn, path)
	}
	return nil
}
