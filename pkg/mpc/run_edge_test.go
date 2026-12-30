package mpc

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/report"
)

// Without a card list, cards appear in the XML in the order received; the same
// card delivered twice is merged into one <card> with combined slots.
func TestRunKeepsReceivedOrder(t *testing.T) {
	dir := t.TempDir()
	m := New(&Config{ProjectPath: dir, ProjectName: "proj", CardsFolder: dir, AbsPath: fakeAbs}, zap.NewNop().Sugar())
	b := card(1, "Bravo", "lea", "2")
	a := card(1, "Alpha", "lea", "1")
	ch := resultsChan(
		report.Result{Card: b, Status: report.StatusRendered},
		report.Result{Card: card(1, "Bad", "lea", "3"), Status: report.StatusFailed, Err: errors.New("x")},
		report.Result{Card: a, Status: report.StatusSkipped},
		report.Result{Card: b, Status: report.StatusRendered},
	)
	if written, err := m.Run(ch); err != nil || !written {
		t.Fatalf("Run = %v, %v", written, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "proj.xml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Contains(s, "Bad") {
		t.Errorf("failed card in XML:\n%s", s)
	}
	first, second := strings.Index(s, "Bravo"), strings.Index(s, "Alpha")
	if first < 0 || second < 0 || first > second {
		t.Errorf("order not preserved:\n%s", s)
	}
	if !strings.Contains(s, "<slots>0,2</slots>") || !strings.Contains(s, "<slots>1</slots>") {
		t.Errorf("unexpected slots:\n%s", s)
	}
}

// A project name with path characters or non-ASCII letters is sanitized, so the
// XML always lands directly in ProjectPath under a non-hidden name.
func TestRunSanitizesProjectNameInXMLPath(t *testing.T) {
	tests := []struct{ project, file string }{
		{"My Deck", "my_deck.xml"},
		{"../evil", "evil.xml"},
		{"日本", "project.xml"},
		{"", "project.xml"},
	}
	for _, tc := range tests {
		t.Run(tc.project, func(t *testing.T) {
			dir := t.TempDir()
			m := New(&Config{ProjectPath: dir, ProjectName: tc.project}, zap.NewNop().Sugar())
			if _, err := m.Run(resultsChan(report.Result{Card: sampleCards()[0], Status: report.StatusRendered})); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, tc.file)); err != nil {
				entries, _ := os.ReadDir(dir)
				t.Errorf("want %s: %v (dir: %v)", tc.file, err, entries)
			}
		})
	}
}

// An existing XML is replaced by the new one and no temp files stay behind.
func TestRunReplacesExistingXML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proj.xml")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(&Config{ProjectPath: dir, ProjectName: "proj"}, zap.NewNop().Sugar())
	if _, err := m.Run(resultsChan(report.Result{Card: sampleCards()[0], Status: report.StatusRendered})); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) == "old" || !strings.Contains(string(got), "Island") {
		t.Errorf("file not replaced: %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("unexpected files: %v", entries)
	}
}

// A failing write leaves the existing XML intact and no temp file behind.
func TestRunWriteFailureLeavesNoTempFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced here")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "proj.xml")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) }) // restore so TempDir cleanup works

	m := New(&Config{ProjectPath: dir, ProjectName: "proj"}, zap.NewNop().Sugar())
	written, err := m.Run(resultsChan(report.Result{Card: sampleCards()[0], Status: report.StatusRendered}))
	if err == nil || written {
		t.Fatalf("Run = %v, %v; want error", written, err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Errorf("existing file changed: %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("unexpected files: %v", entries)
	}
}

// If the target cannot be replaced (it is a directory), the temp file is cleaned up.
func TestRunRenameFailureCleansTempFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "proj.xml"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(&Config{ProjectPath: dir, ProjectName: "proj"}, zap.NewNop().Sugar())
	written, err := m.Run(resultsChan(report.Result{Card: sampleCards()[0], Status: report.StatusRendered}))
	if err == nil || written {
		t.Fatalf("Run = %v, %v; want error", written, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}
}
