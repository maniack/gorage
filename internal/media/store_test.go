package media

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := OpenStore("file://" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Put(t.Context(), "photos/1/abc/full.jpg", []byte("jpeg")); err != nil {
		t.Fatal(err)
	}
	r, size, err := s.Open(t.Context(), "photos/1/abc/full.jpg")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	_ = r.Close()
	if string(data) != "jpeg" || size != 4 {
		t.Fatalf("got %q (%d)", data, size)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "photos", "1", "abc")); len(entries) != 1 {
		t.Errorf("expected only the blob, no sidecar files: %v", entries)
	}
	if err := s.Delete(t.Context(), "photos/1/abc/full.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), "photos/1/abc/full.jpg"); err != nil {
		t.Errorf("deleting a missing blob: %v", err)
	}
	if _, _, err := s.Open(t.Context(), "photos/1/abc/full.jpg"); !errors.Is(err, ErrNotFound) {
		t.Errorf("open missing: %v", err)
	}
}

func TestOpenStoreRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	s, err := OpenStore("file://./var/blobs")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Put(t.Context(), "k", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join("var", "blobs", "k")); err != nil {
		t.Errorf("blob not under ./var/blobs: %v", err)
	}
	for _, bad := range []string{"s3://bucket", "file://", "/plain/path"} {
		if _, err := OpenStore(bad); err == nil {
			t.Errorf("OpenStore(%q) succeeded", bad)
		}
	}
}
