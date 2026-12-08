package run

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/TheEisbaer/kiln/internal/seal"
)

// Resume names the Claude Code session a run resumes (ADR 0053): the earlier
// run whose record holds it, and its session_id.
type Resume struct {
	Run     string `json:"run"`
	Session string `json:"session"`
}

// The labels of a resumed run's container. They are not matched: a repeat
// takes them from the container, as it takes kiln.parent-tree.
const (
	labelResumeRun     = "kiln.resume-run"
	labelResumeSession = "kiln.resume-session"
)

// sessionTar is the file of a run's record that holds its sessions, the tar of
// /home/kiln/.claude/projects (sessionsPath).
const sessionTar = "session.tar"

// maxSession bounds the sum of the sizes of a session.tar's entries that a
// run resumes from, since placing holds it in memory. A test may lower it.
var maxSession int64 = 64 << 20

// sessionID is the form of a session_id that a run resumes: a lowercase UUID.
var sessionID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ErrNotResumable is what Resumable's refusal matches.
var ErrNotResumable = errors.New("the session cannot be resumed")

// checkResume judges a session to resume for the run id. The session's ID
// comes from an earlier run's output, so it is judged although no shell
// evaluates it.
func checkResume(id string, res Resume) error {
	if err := seal.CheckRunID(res.Run); err != nil {
		return fmt.Errorf("the run whose session is resumed: %w", err)
	}
	if res.Run == id {
		return fmt.Errorf("the run %s cannot resume its own session", id)
	}
	if !sessionID.MatchString(res.Session) {
		return fmt.Errorf("the session %q to resume is not a lowercase UUID", res.Session)
	}
	return nil
}

// resumeOf is the session a container's labels name: nil without the labels,
// and an error for labels that fail checkResume.
func resumeOf(id string, labels map[string]string) (*Resume, error) {
	res := Resume{Run: labels[labelResumeRun], Session: labels[labelResumeSession]}
	if res.Run == "" && res.Session == "" {
		return nil, nil
	}
	if err := checkResume(id, res); err != nil {
		return nil, fmt.Errorf("the container kiln-run-%s names a session to resume that is refused: %w", id, err)
	}
	return &res, nil
}

// Resumable reports whether run earlier's record holds the session session in
// a form a run can resume from: <runs>/<earlier>/session.tar is there and a
// tar, the sum of its entries' sizes is at most maxSession, every entry is
// projects/ or under it, a directory or a regular file whose name is not
// absolute, has no "..", is not given twice and is not under a name that is
// not a directory, and it holds projects/<one directory>/<session>.jsonl as a
// regular file that is not empty. Otherwise it returns an error that wraps
// ErrNotResumable and says why. It reads only the tar's headers, and writes
// nothing: the record is never unpacked on the developer's machine
// (ADR 0038).
func Resumable(runs, earlier, session string) error {
	refuse := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrNotResumable, fmt.Sprintf(format, a...))
	}
	if err := seal.CheckRunID(earlier); err != nil {
		return refuse("%v", err)
	}
	if !sessionID.MatchString(session) {
		return refuse("the session %q is not a lowercase UUID", session)
	}
	name := filepath.Join(runs, earlier, sessionTar)
	f, err := os.Open(name)
	if err != nil {
		return refuse("the record of run %s has no readable %s: %v", earlier, sessionTar, err)
	}
	defer f.Close()

	transcript := false
	var size int64
	types := map[string]byte{} // the names given, cleaned, by type
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return refuse("the %s of run %s is not a readable tar: %v", sessionTar, earlier, err)
		}
		if strings.HasPrefix(hdr.Name, "/") {
			return refuse("%q is an absolute name", hdr.Name)
		}
		parts := strings.Split(strings.TrimSuffix(hdr.Name, "/"), "/")
		if slices.Contains(parts, "..") {
			return refuse("%q has \"..\"", hdr.Name)
		}
		clean := path.Clean(hdr.Name)
		parts = strings.Split(clean, "/")
		if parts[0] != "projects" {
			return refuse("%q is not under projects/", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeDir:
		default:
			return refuse("%q is of the tar type %q, not a directory or a regular file", hdr.Name, hdr.Typeflag)
		}
		if _, ok := types[clean]; ok {
			return refuse("%q is given twice", clean)
		}
		for i := 1; i < len(parts); i++ {
			if t, ok := types[strings.Join(parts[:i], "/")]; ok && t != tar.TypeDir {
				return refuse("%q is under a name that is not a directory", clean)
			}
		}
		types[clean] = hdr.Typeflag
		if hdr.Typeflag == tar.TypeReg {
			size += hdr.Size
			if size > maxSession {
				return refuse("its entries hold more than %d bytes", maxSession)
			}
			if len(parts) == 3 && parts[2] == session+".jsonl" && hdr.Size > 0 {
				transcript = true
			}
		}
	}
	if !transcript {
		return refuse("the %s of run %s holds no projects/<dir>/%s.jsonl that is a regular file and not empty", sessionTar, earlier, session)
	}
	return nil
}
