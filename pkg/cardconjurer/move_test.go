package cardconjurer

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestMoveFileAtomicNonEXDEVErrorNoFallback(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(t.TempDir(), "nope")
	err := moveFileAtomic(missing, filepath.Join(dir, "c.png"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want the rename error (not exist)", err)
	}
	var le *os.LinkError
	if !errors.As(err, &le) || le.Op != "rename" {
		t.Errorf("err = %v, want wrapped rename LinkError", err)
	}
	if e, _ := os.ReadDir(dir); len(e) != 0 {
		t.Errorf("leftovers: %v", e)
	}
}

func TestIsCrossDevice(t *testing.T) {
	if !isCrossDevice(&os.LinkError{Op: "rename", Err: syscall.EXDEV}) {
		t.Error("EXDEV link error not detected")
	}
	if isCrossDevice(&os.LinkError{Op: "rename", Err: syscall.ENOENT}) {
		t.Error("ENOENT detected as cross-device")
	}
	if isCrossDevice(errors.New("x")) {
		t.Error("plain error detected as cross-device")
	}
}

func TestCopyThenRenameMode(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	if err := os.WriteFile(src, []byte("d"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "dst.png")
	if err := copyThenRename(src, dst); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not meaningful on Windows")
	}
	fi, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", fi.Mode().Perm())
	}
}
