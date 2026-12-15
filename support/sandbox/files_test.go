package sandbox

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestArchiveIncludesOnlyRegularSandboxFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "readme.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "pkg", "index.js"), []byte("skip"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	files, truncated := List(root)
	if truncated || !slices.Equal(files, []string{"docs/readme.md"}) {
		t.Fatalf("files = %#v, truncated = %v", files, truncated)
	}
	summary, err := InspectArchive(root)
	if err != nil || summary.Files != 1 || summary.Bytes != 5 {
		t.Fatalf("summary = %#v, err = %v", summary, err)
	}

	var archived bytes.Buffer
	if err := WriteArchive(&archived, root); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(archived.Bytes()), int64(archived.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 1 || reader.File[0].Name != "docs/readme.md" {
		t.Fatalf("archive entries = %#v", reader.File)
	}
	content, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer content.Close()
	var got bytes.Buffer
	if _, err := got.ReadFrom(content); err != nil {
		t.Fatal(err)
	}
	if got.String() != "hello" {
		t.Fatalf("archived content = %q", got.String())
	}
}
