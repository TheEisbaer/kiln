package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScriptsParse(t *testing.T) {
	write := func(t *testing.T, script string, mode os.FileMode) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "s"), []byte(script), mode); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if err := scriptsParse(write(t, "#!/bin/sh\nif true; then echo ok; fi\n", 0o755)); err != nil {
		t.Errorf("a valid script: %v", err)
	}
	if err := scriptsParse(write(t, "#!/bin/sh\nif true; then\n", 0o755)); err == nil || !strings.Contains(err.Error(), "sh -n") {
		t.Errorf("a syntax error: %v", err)
	}
	if err := scriptsParse(write(t, "#!/bin/sh\necho ok\n", 0o644)); err == nil || !strings.Contains(err.Error(), "not executable") {
		t.Errorf("not executable: %v", err)
	}
	if err := scriptsParse(t.TempDir()); err == nil {
		t.Error("an empty directory: no error")
	}
	if err := scriptsParse(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing directory: no error")
	}
}

// TestKilnUpRefusesInClaudeCode runs the start script inside what looks like
// a Claude Code session, with the upstream and the credential command both in
// the environment and in the settings: it refuses first, and prints neither.
func TestKilnUpRefusesInClaudeCode(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := `{"env": {"ANTHROPIC_BASE_URL": "https://upstream-marker-settings.invalid"}, "apiKeyHelper": "echo command-marker-settings"}`
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "../"+scriptsDir+"/kiln-up")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"CLAUDECODE=1",
		"KILN_CLAUDE_UPSTREAM=https://upstream-marker-env.invalid",
		"KILN_CLAUDE_CREDENTIAL_COMMAND=echo command-marker-env",
	}
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 2 {
		t.Errorf("exit: %v, want status 2", err)
	}
	if !strings.Contains(string(out), "inside a Claude Code session") {
		t.Errorf("output %q does not say why", out)
	}
	for _, marker := range []string{"upstream-marker-settings", "command-marker-settings", "upstream-marker-env", "command-marker-env"} {
		if strings.Contains(string(out), marker) {
			t.Errorf("output %q holds %s", out, marker)
		}
	}
}

// TestKilnUpMakesSettingsAbsolute runs the start script up to its source
// check, which fails, and reads the line that names the settings file.
func TestKilnUpMakesSettingsAbsolute(t *testing.T) {
	script, err := filepath.Abs("../" + scriptsDir + "/kiln-up")
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(t *testing.T, dir string, extra ...string) string {
		t.Helper()
		cmd := exec.Command("sh", script)
		cmd.Dir = dir
		cmd.Env = append([]string{
			"PATH=" + os.Getenv("PATH"),
			"HOME=" + t.TempDir(),
			"KILN_SOURCE=" + filepath.Join(t.TempDir(), "missing"),
		}, extra...)
		out, err := cmd.CombinedOutput()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 2 {
			t.Errorf("exit: %v, want status 2; output %q", err, out)
		}
		if !strings.Contains(string(out), "is not Kiln's source") {
			t.Errorf("output %q does not stop at the source check", out)
		}
		return string(out)
	}
	lines := func(out string) (n int, got string) {
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "kiln-up: the settings file is ") || !strings.HasPrefix(l, "kiln-up: ") && l != "" {
				n++
				got = l
			}
		}
		return
	}

	t.Run("a relative path", func(t *testing.T) {
		w := t.TempDir()
		write(filepath.Join(w, "sub", "settings.json"))
		other := t.TempDir()
		write(filepath.Join(other, "sub", "settings.json"))
		real, err := filepath.EvalSymlinks(w)
		if err != nil {
			t.Fatal(err)
		}
		out := run(t, w, "KILN_SETTINGS=sub/settings.json", "CDPATH="+other)
		want := "kiln-up: the settings file is " + real + "/sub/settings.json"
		if n, got := lines(out); n != 1 || got != want {
			t.Errorf("output %q, want exactly the line %q", out, want)
		}
	})
	t.Run("an absolute path", func(t *testing.T) {
		abs := filepath.Join(t.TempDir(), "settings.json")
		write(abs)
		out := run(t, t.TempDir(), "KILN_SETTINGS="+abs)
		want := "kiln-up: the settings file is " + abs
		if n, got := lines(out); n != 1 || got != want {
			t.Errorf("output %q, want exactly the line %q", out, want)
		}
	})
}

// TestKilnUpBuildsItsOwnCheckout runs a copy of the start script, under
// <dir>/x/scripts/, without KILN_SOURCE: it takes <dir>/x, with symlinks
// resolved, as the source, and stops at the source check.
func TestKilnUpBuildsItsOwnCheckout(t *testing.T) {
	script, err := os.ReadFile("../" + scriptsDir + "/kiln-up")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "x", "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "x", "scripts", "kiln-up")
	if err := os.WriteFile(copied, script, 0o755); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(dir, "x"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", copied)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 2 {
		t.Errorf("exit: %v, want status 2; output %q", err, out)
	}
	if want := "kiln-up: " + real + " is not Kiln's source"; !strings.Contains(string(out), want) {
		t.Errorf("output %q, want %q", out, want)
	}
}

// TestKilnUpStopsOffMain runs the start script with a source that is one
// commit behind main of the instance's copy, which is itself one behind the
// Git host until the script's own fetch. A stub docker logs its arguments and
// fails, so that the log shows whether the script got as far as the engine.
func TestKilnUpStopsOffMain(t *testing.T) {
	script, err := filepath.Abs("../" + scriptsDir + "/kiln-up")
	if err != nil {
		t.Fatal(err)
	}
	gitEnv := append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
	git := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = gitEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// setup returns the source, the copy, the commits A and B, and the
	// directory of the stubs. The host's main is at B, the copy's and the
	// source's at A.
	setup := func(t *testing.T) (src, copy, a, b, stubs string) {
		dir := t.TempDir()
		host, src, copy, stubs := filepath.Join(dir, "host.git"), filepath.Join(dir, "src"), filepath.Join(dir, "copy.git"), filepath.Join(dir, "stubs")
		git(t, dir, "init", "--bare", "--initial-branch=main", host)
		git(t, dir, "clone", "--quiet", host, src)
		git(t, src, "switch", "--quiet", "-c", "main")
		if err := os.MkdirAll(filepath.Join(src, "cmd", "core"), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, text := range map[string]string{"go.mod": "module x\n", "cmd/core/main.go": "package main\n"} {
			if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git(t, src, "add", ".")
		git(t, src, "commit", "--quiet", "-m", "a")
		git(t, src, "push", "--quiet", "origin", "main")
		a = git(t, src, "rev-parse", "HEAD")
		git(t, dir, "clone", "--quiet", "--bare", host, copy)
		if err := os.WriteFile(filepath.Join(src, "more"), []byte("more\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, src, "add", ".")
		git(t, src, "commit", "--quiet", "-m", "b")
		git(t, src, "push", "--quiet", "origin", "main")
		b = git(t, src, "rev-parse", "HEAD")
		git(t, src, "reset", "--quiet", "--hard", a)
		git(t, copy, "remote", "set-url", "origin", host)
		if err := os.Mkdir(stubs, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{
			"docker": "#!/bin/sh\necho \"$*\" >>\"$DOCKER_LOG\"\nexit 1\n",
			"shasum": "#!/bin/sh\nexit 0\n",
		} {
			if err := os.WriteFile(filepath.Join(stubs, name), []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	run := func(t *testing.T, src, stubs string, extra ...string) (out string, code int, dockerLog string) {
		t.Helper()
		log := filepath.Join(t.TempDir(), "docker.log")
		cmd := exec.Command("sh", script)
		cmd.Env = append([]string{
			"PATH=" + stubs + ":" + os.Getenv("PATH"),
			"HOME=" + t.TempDir(),
			"KILN_DATA=" + t.TempDir(),
			"KILN_SOURCE=" + src,
			"DOCKER_LOG=" + log,
			"GIT_CONFIG_GLOBAL=/dev/null",
		}, extra...)
		b, err := cmd.CombinedOutput()
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		l, _ := os.ReadFile(log)
		return string(b), code, string(l)
	}

	t.Run("behind main", func(t *testing.T) {
		src, copy, a, b, stubs := setup(t)
		out, code, log := run(t, src, stubs, "KILN_REPO="+copy)
		if code != 2 {
			t.Errorf("exit %d, want 2; output %q", code, out)
		}
		for _, want := range []string{a, b, "on the branch main", "KILN_OFF_MAIN"} {
			if !strings.Contains(out, want) {
				t.Errorf("output %q does not hold %q", out, want)
			}
		}
		if log != "" {
			t.Errorf("docker was called: %q", log)
		}
	})
	t.Run("with KILN_OFF_MAIN=1", func(t *testing.T) {
		src, copy, a, b, stubs := setup(t)
		out, _, log := run(t, src, stubs, "KILN_REPO="+copy, "KILN_OFF_MAIN=1")
		if !strings.HasPrefix(log, "version") {
			t.Errorf("docker log %q, want a call of version; output %q", log, out)
		}
		if !strings.Contains(out, "KILN_OFF_MAIN=1, so the source") || !strings.Contains(out, a) || !strings.Contains(out, "main of Kiln's repo is at "+b) {
			t.Errorf("output %q", out)
		}
	})
	t.Run("with another value of KILN_OFF_MAIN", func(t *testing.T) {
		src, copy, _, _, stubs := setup(t)
		out, code, log := run(t, src, stubs, "KILN_REPO="+copy, "KILN_OFF_MAIN=0")
		if code != 2 || log != "" || !strings.Contains(out, "KILN_OFF_MAIN") {
			t.Errorf("exit %d, docker log %q, output %q", code, log, out)
		}
	})
	t.Run("at main", func(t *testing.T) {
		src, copy, _, b, stubs := setup(t)
		git(t, src, "pull", "--quiet", "--ff-only")
		if got := git(t, src, "rev-parse", "HEAD"); got != b {
			t.Fatalf("the source is at %s, want %s", got, b)
		}
		out, _, log := run(t, src, stubs, "KILN_REPO="+copy)
		if !strings.HasPrefix(log, "version") {
			t.Errorf("docker log %q, want a call of version; output %q", log, out)
		}
	})
	t.Run("a source that is not a checkout", func(t *testing.T) {
		src, copy, _, _, stubs := setup(t)
		if err := os.RemoveAll(filepath.Join(src, ".git")); err != nil {
			t.Fatal(err)
		}
		out, code, log := run(t, src, stubs, "KILN_REPO="+copy)
		if code != 2 || log != "" || !strings.Contains(out, "not a Git checkout") {
			t.Errorf("exit %d, docker log %q, output %q", code, log, out)
		}
	})
	t.Run("with KILN_SETTINGS", func(t *testing.T) {
		if _, err := exec.LookPath("jq"); err != nil {
			t.Skip("jq is not on PATH")
		}
		src, copy, a, b, stubs := setup(t)
		settings := filepath.Join(t.TempDir(), "settings.json")
		body := `{"repos":[{"name":"kiln","copy":"` + copy + `","own":true}]}`
		if err := os.WriteFile(settings, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		out, code, log := run(t, src, stubs, "KILN_SETTINGS="+settings)
		if code != 2 || log != "" || !strings.Contains(out, a) || !strings.Contains(out, b) {
			t.Errorf("exit %d, docker log %q, output %q", code, log, out)
		}
	})
}
