package track

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.csv")
	l, old, err := OpenLog(path)
	if err != nil || len(old) != 0 {
		t.Fatalf("a new file: %d, %v", len(old), err)
	}
	k := New()
	k.OnDone = l.Add
	m := writing(75, 25)
	m.ID = `odd, "name"`
	k.Snapshot(snap(0, m), at(0))
	k.Snapshot(snap(1), at(1))
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if i, err := os.Stat(path); err != nil || i.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", i.Mode(), err)
	}
	// A crash left half a line.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprint(f, "2026-01-01T00:00")
	f.Close()
	l, old, err = OpenLog(path)
	if err != nil || len(old) != 1 {
		t.Fatalf("read back %+v, %v", old, err)
	}
	if r := old[0]; r.Model != m.ID || r.ID != "r" || r.Tokens != 75 || r.Prompt != 500 || r.AvgTPS() != 25 || !r.End.Equal(at(1)) {
		t.Errorf("read back %+v", r)
	}
	for i := range keepDone + 5 {
		l.Add(Request{ID: fmt.Sprint(i), End: at(float64(i))})
	}
	l.Close()
	if l, old, err = OpenLog(path); err != nil || len(old) != keepDone || old[0].ID != fmt.Sprint(keepDone+4) {
		t.Fatalf("%d read back, newest %q, %v", len(old), old[0].ID, err)
	}
	l.Close()
}

func TestHistoryLeavesOtherFilesAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt")
	const notes = "my own notes"
	if err := os.WriteFile(path, []byte(notes), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenLog(path); err == nil || !strings.Contains(err.Error(), "left alone") {
		t.Errorf("error = %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != notes {
		t.Errorf("the file now holds %q", raw)
	}
}
