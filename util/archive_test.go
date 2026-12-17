package util

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveRejectsUnsafeEntries(t *testing.T) {
	for _, name := range []string{"../outside.tex", "/absolute.tex", `folder\..\outside.tex`, "C:/outside.tex"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "input.zip")
			f, e := os.Create(file)
			if e != nil {
				t.Fatal(e)
			}
			w := zip.NewWriter(f)
			entry, e := w.Create(name)
			if e != nil {
				t.Fatal(e)
			}
			_, _ = entry.Write([]byte("test"))
			_ = w.Close()
			_ = f.Close()
			if e = ExtractZIP(file, filepath.Join(dir, "files"), 1024, 10); e == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
}
func TestArchiveExpansionLimit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "input.zip")
	f, _ := os.Create(file)
	w := zip.NewWriter(f)
	entry, _ := w.Create("a.tex")
	_, _ = entry.Write(make([]byte, 2048))
	_ = w.Close()
	_ = f.Close()
	if e := ExtractZIP(file, filepath.Join(dir, "files"), 1024, 10); e == nil {
		t.Fatal("oversized archive accepted")
	}
}
