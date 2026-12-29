package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

func (c *chain) prepare(name, src, path, previous string, g *mission.Goal) error {
	if !filepath.IsAbs(path) {
		return errors.New("provide absolute ORCH_HANDOFF")
	}
	want := "MANGO HELLO, ADA"
	c.Row = "R05"

	if name == "codex" {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
			return errors.New("missing handoff")
		}
		data, err := os.ReadFile(path)
		if err != nil || sum(data) != previous {
			return errors.New("handoff digest mismatch")
		}
		if err := os.WriteFile(filepath.Join(src, "greet.sh"), data, 0755); err != nil {
			return err
		}
		c.Parent = previous
		c.Row = "R10"
		want += " LIME"

	} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return errors.New("handoff path occupied")
	}
	g.Statement = statement(c.Row)
	file := filepath.Join(src, "tests", "acceptance.sh")
	original, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if bytes.Count(original, []byte("HELLO, ADA")) != 1 {
		return errors.New("unexpected acceptance fixture")
	}
	script := strings.Replace(string(original), "HELLO, ADA", want, 1)
	script += fmt.Sprintf("expect 'mixed name' '%s' --shout 'Lin Yu'\n", strings.Replace(want, "ADA", "LIN YU", 1))
	script += fmt.Sprintf("expect 'default shout' '%s' --shout\n", strings.Replace(want, "ADA", "WORLD", 1))
	if err := os.WriteFile(file, []byte(script), 0755); err != nil {
		return err
	}
	g.Constraints[0] = "check:acceptance:" + strings.TrimPrefix(sum([]byte(script)), "sha256:") + ":tests/acceptance.sh"
	return nil
}

func checkScope(src, dst string, data []byte) error {
	if err := os.WriteFile(filepath.Join(src, "greet.sh"), data, 0755); err != nil {
		return err
	}
	expected, err := workspace.ArtifactDigest(src)
	if err != nil {
		return err
	}
	got, err := workspace.ArtifactDigest(dst)
	if err != nil {
		return err
	}
	if got != expected {
		return errors.New("changes outside approved file or mode")
	}
	return nil
}

func publish(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func statement(row string) string {
	text := "Edit only greet.sh. Implement --shout using Bash parameter expansion to uppercase the entire greeting, then prepend the selected prefix value and one space."
	if row == "R10" {
		text = "Edit only greet.sh. Preserve the existing --shout prefix and uppercase greeting, and append one space followed by the selected suffix value to --shout output."
	}
	return text + " Preserve normal greetings and errors. Change the file directly. Do not run tests, commit or modify any other file. Work only in this directory. Reply briefly."
}
