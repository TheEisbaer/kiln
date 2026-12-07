package seal

import (
	"archive/tar"
	"bytes"
	"io"
	"strings"
	"testing"
	"time"
)

// TestPlacingSession checks what placing writes for a resumed run (ADR 0053):
// the earlier run's session under home/kiln/.claude/, owned by the run's user
// and dated at the placing, and nothing under home/ without one.
func TestPlacingSession(t *testing.T) {
	work := tarOf(t, file("NOTES.md", 0o644, "# Notes\n"))
	old := func(e tarEntry) tarEntry {
		e.hdr.ModTime = time.Now().AddDate(0, 0, -40)
		return e
	}
	const transcript = "projects/-work/0b7c4a7e-2d3f-4c55-9e1a-7f6b5c4d3e2f.jsonl"
	session := tarOf(t,
		old(tarEntry{hdr: foreign(tar.Header{Typeflag: tar.TypeDir, Name: "projects/", Mode: 0o700})}),
		old(tarEntry{hdr: foreign(tar.Header{Typeflag: tar.TypeDir, Name: "projects/-work/", Mode: 0o700})}),
		old(file(transcript, 0o600, "{}\n")),
	)

	archive, err := placing(bytes.NewReader(work), nil, bytes.NewReader(session), []byte("i\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]tar.Header{}
	data := map[string]string{}
	tr := tar.NewReader(bytes.NewReader(archive))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		got[hdr.Name], data[hdr.Name] = *hdr, string(b)
	}
	for _, want := range []string{sessionDir + "/", sessionDir + "/projects/", sessionDir + "/projects/-work/", sessionDir + "/" + transcript} {
		h, ok := got[want]
		if !ok {
			t.Errorf("%s is not placed", want)
			continue
		}
		if h.Uid != runUID || h.Gid != runUID || h.Uname != "" || h.PAXRecords["SCHILY.xattr.com.apple.provenance"] != "" {
			t.Errorf("%s is owned by %d:%d %q, with %v", want, h.Uid, h.Gid, h.Uname, h.PAXRecords)
		}
		if d := time.Since(h.ModTime); d < -time.Minute || d > time.Minute {
			t.Errorf("%s is dated %s, not at the placing", want, h.ModTime)
		}
	}
	if h := got[sessionDir+"/"+transcript]; h.Mode != 0o600 || data[sessionDir+"/"+transcript] != "{}\n" {
		t.Errorf("the transcript has the mode %o and holds %q", h.Mode, data[sessionDir+"/"+transcript])
	}
	// /work keeps the times of its own tar.
	if h := got[workDir+"/NOTES.md"]; time.Since(h.ModTime) > time.Minute {
		t.Errorf("work/NOTES.md is dated %s", h.ModTime)
	}

	// Without a session, nothing is under home/.
	archive, err = placing(bytes.NewReader(work), nil, nil, []byte("i\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	tr = tar.NewReader(bytes.NewReader(archive))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(hdr.Name, "home/") {
			t.Errorf("a run that resumes nothing has %s", hdr.Name)
		}
	}

	// Its names are judged as those of /work are.
	for _, bad := range []tarEntry{file("../escape", 0o644, "x"), file("/abs", 0o644, "x"),
		{hdr: tar.Header{Typeflag: tar.TypeFifo, Name: "projects/fifo"}}} {
		if _, err := placing(bytes.NewReader(work), nil, bytes.NewReader(tarOf(t, bad)), []byte("i\n"), nil); err == nil {
			t.Errorf("the session's %q is placed", bad.hdr.Name)
		}
	}
}
