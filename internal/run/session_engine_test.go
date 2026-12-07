package run

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// resumedModel is the model a resumed run of the test changes to, as a
// send-back changes implement's (ADR 0030).
const resumedModel = "claude-opus-5-5"

// testResumed is the engine cases of a run that resumes an earlier run's
// session (ADR 0053), in order, since all but one resume the same session: a
// run A finishes and is removed; a run B resumes A's session in a new
// container on another model; a run whose container is killed after it is
// placed is started again, once with the same inputs and once without
// Resume, and resumes either way. A run that resumes a transcript Claude Code
// cannot read ends before system/init.
func testResumed(t *testing.T, f *fixture) {
	a := f.newCase(t, "res-a")
	if code, out, errOut := f.kiln(t, a, "", true); code != 0 {
		t.Fatalf("run A: exit status %d\n%s\n%s", code, out, errOut)
	}
	f.assertDone(t, a)
	recA := readRecordOf(t, f, a)
	session := recA.Result.SessionID
	earlier := filepath.Join(f.runs, a.id, "session.tar")
	sumA := sumOf(t, earlier)
	// After every case: the earlier record is read, never changed.
	defer func() {
		if got := sumOf(t, earlier); got != sumA {
			t.Errorf("A's session.tar changed: %s, was %s", got, sumA)
		}
	}()
	resumed := func(c testCase) testCase {
		c.in.Model = resumedModel
		c.in.Resume = &Resume{Run: a.id, Session: session}
		return c
	}

	t.Run("resumed in a new container on another model", func(t *testing.T) {
		b := resumed(f.newCase(t, "res-b"))
		if code, out, errOut := f.kiln(t, b, "", true); code != 0 {
			t.Fatalf("run B: exit status %d\n%s\n%s", code, out, errOut)
		}
		rec := readRecordOf(t, f, b)
		if rec.Result == nil || rec.Result.SessionID != session || rec.ModelSeen != resumedModel ||
			rec.Inputs.Resume == nil || *rec.Inputs.Resume != *b.in.Resume {
			t.Errorf("B's record is %+v, inputs %+v, want the session %s on %s", rec, rec.Inputs, session, resumedModel)
		}
		// The totals are restored, so B's cost holds A's.
		if rec.Result != nil && rec.Result.TotalCostUSD <= recA.Result.TotalCostUSD {
			t.Errorf("B's cost is %v, not more than A's %v", rec.Result.TotalCostUSD, recA.Result.TotalCostUSD)
		}
		if !strings.Contains(readAll(t, filepath.Join(f.runs, b.id, "result.json")), `"resume": {`) {
			t.Error("result.json has no inputs.resume")
		}

		// The upstream saw A's two requests, then B's, all in A's session; B's
		// on the resumed model and with the history.
		var requests []map[string]any
		for _, line := range strings.Split(must(t, "logs", f.upstream), "\n") {
			var r map[string]any
			if json.Unmarshal([]byte(line), &r) == nil && r["kind"] == "request" && r["session"] == session && r["path"] == "/v1/messages" {
				requests = append(requests, r)
			}
		}
		if len(requests) < 3 {
			t.Fatalf("the upstream saw %d requests of the session, want A's 2 and B's", len(requests))
		}
		for i, r := range requests {
			want := model
			if i >= 2 {
				want = resumedModel
			}
			if r["model"] != want {
				t.Errorf("request %d of the session has the model %v, want %s", i+1, r["model"], want)
			}
		}
		if first, firstA := requests[2]["messages"].(float64), requests[0]["messages"].(float64); first <= firstA {
			t.Errorf("B's first request has %v messages, A's first %v: the history did not come along", first, firstA)
		}

		// B's own record holds the transcript under the same name.
		if !holdsTranscript(t, filepath.Join(f.runs, b.id, "session.tar"), session) {
			t.Errorf("B's session.tar holds no %s.jsonl: %q", session, tarNames(t, filepath.Join(f.runs, b.id, "session.tar")))
		}
	})

	t.Run("resumed, killed after place, then started again", func(t *testing.T) {
		// Carried as the core carries a run in the store: placed again into
		// the container that never started, with the session again.
		c := resumed(f.newCase(t, "res-kill"))
		if code, out, errOut := f.kiln(t, c, "place:exit", true); code != exitAfterStep {
			t.Fatalf("exit status %d, want %d\n%s\n%s", code, exitAfterStep, out, errOut)
		}
		if got := must(t, "inspect", "--format", `{{index .Config.Labels "kiln.resume-run"}} {{index .Config.Labels "kiln.resume-session"}}`, "kiln-run-"+c.id); got != a.id+" "+session {
			t.Errorf("the container's resume labels are %q", got)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		v, err := Carry(ctx, c.in, nil, io.Discard)
		if err != nil || !v.Finished || v.Session != session || v.Resumed == nil || *v.Resumed != *c.in.Resume {
			t.Fatalf("Carry: %+v, %v", v, err)
		}
		if err := Remove(t.Context(), c.in); err != nil {
			t.Fatal(err)
		}

		// Started again without Resume, as `kiln run` by hand: the container's
		// labels decide, and the run resumes.
		d := resumed(f.newCase(t, "res-kill-nil"))
		if code, out, errOut := f.kiln(t, d, "place:exit", true); code != exitAfterStep {
			t.Fatalf("exit status %d, want %d\n%s\n%s", code, exitAfterStep, out, errOut)
		}
		d.in.Resume = nil
		if code, out, errOut := f.kiln(t, d, "", true); code != 0 {
			t.Fatalf("started again: exit status %d\n%s\n%s", code, out, errOut)
		}
		rec := readRecordOf(t, f, d)
		if rec.Result == nil || rec.Result.SessionID != session || rec.Inputs.Resume == nil || rec.Inputs.Resume.Session != session {
			t.Errorf("the record is %+v, inputs %+v, want the session %s resumed", rec, rec.Inputs, session)
		}
	})

	t.Run("a transcript Claude Code cannot read", func(t *testing.T) {
		unread := newSessionID(t)
		bad := "steptest-" + f.id + "-res-badrec"
		writeIn(t, f.runs, bad+"/session.tar", string(writeTar(t, []tarFile{
			{hdr: tar.Header{Typeflag: tar.TypeDir, Name: "projects/", Mode: 0o700}},
			{hdr: tar.Header{Typeflag: tar.TypeDir, Name: "projects/-work/", Mode: 0o700}},
			{hdr: tar.Header{Typeflag: tar.TypeReg, Name: "projects/-work/" + unread + ".jsonl", Mode: 0o600, Size: 9}, data: "not json\n"},
		})), 0o644)
		if err := Resumable(f.runs, bad, unread); err != nil {
			t.Fatalf("Resumable: %v", err)
		}
		c := f.newCase(t, "res-unreadable")
		c.in.Resume = &Resume{Run: bad, Session: unread}
		if code, out, errOut := f.kiln(t, c, "", true); code == 0 {
			t.Fatalf("exit status 0, want a failure\n%s\n%s", out, errOut)
		}
		rec := readRecordOf(t, f, c)
		if rec.ModelSeen != "" || rec.Result == nil || rec.Result.Subtype != "error_during_execution" || rec.Result.NumTurns != 0 {
			t.Errorf("the record is %+v, want no system/init and an error_during_execution of 0 turns", rec)
		}
		if got := readAll(t, filepath.Join(f.runs, c.id, "stderr.txt")); !strings.Contains(got, "No conversation found") {
			t.Errorf("stderr.txt is %q", got)
		}
	})
}

// readRecordOf reads a case's result.json.
func readRecordOf(t *testing.T, f *fixture, c testCase) record {
	t.Helper()
	var rec record
	if err := json.Unmarshal([]byte(readAll(t, filepath.Join(f.runs, c.id, "result.json"))), &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

// sumOf is a file's SHA-256.
func sumOf(t *testing.T, name string) string {
	t.Helper()
	return fmt.Sprintf("%x", sha256.Sum256([]byte(readAll(t, name))))
}

// holdsTranscript reports whether a session.tar holds projects/<dir>/<session>.jsonl.
func holdsTranscript(t *testing.T, name, session string) bool {
	t.Helper()
	for _, n := range tarNames(t, name) {
		if parts := strings.Split(n, "/"); len(parts) == 3 && parts[0] == "projects" && parts[2] == session+".jsonl" {
			return true
		}
	}
	return false
}

// newSessionID makes a random session_id of Claude Code's form.
func newSessionID(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
