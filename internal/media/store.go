package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"gocloud.dev/blob"
	"gocloud.dev/blob/fileblob"
	"gocloud.dev/gcerrors"
)

// ErrNotFound is returned for a missing blob.
var ErrNotFound = errors.New("blob not found")

// Store keeps photo files behind an app-owned interface (DESIGN §10.4), so
// swapping the local directory for S3 later touches only OpenStore.
type Store struct {
	bucket *blob.Bucket
}

// OpenStore opens a bucket URL. Only file:// is wired in the MVP; a
// relative path ("file://./var/blobs") is resolved against the working
// directory, which gocloud's URL opener would misread as a host.
func OpenStore(rawURL string) (*Store, error) {
	path, ok := strings.CutPrefix(rawURL, "file://")
	if !ok {
		return nil, fmt.Errorf("blob url %q: only file:// is supported for now", rawURL)
	}
	if path == "" {
		return nil, errors.New("blob url: empty path")
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("blob url: %w", err)
	}
	b, err := fileblob.OpenBucket(dir, &fileblob.Options{
		CreateDir: true,
		// Write temp files next to the target: on a PVC, os.TempDir is another
		// filesystem and the final rename would fail.
		NoTempDir: true,
		// Content type is always image/jpeg; no sidecar files.
		Metadata: fileblob.MetadataDontWrite,
	})
	if err != nil {
		return nil, fmt.Errorf("open blob store: %w", err)
	}
	return &Store{bucket: b}, nil
}

func (s *Store) Close() error { return s.bucket.Close() }

func (s *Store) Put(ctx context.Context, key string, data []byte) error {
	if err := s.bucket.WriteAll(ctx, key, data, &blob.WriterOptions{ContentType: "image/jpeg"}); err != nil {
		return fmt.Errorf("put blob: %w", err)
	}
	return nil
}

// Open returns a reader and the blob size.
func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	r, err := s.bucket.NewReader(ctx, key, nil)
	if gcerrors.Code(err) == gcerrors.NotFound {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("open blob: %w", err)
	}
	return r, r.Size(), nil
}

// Delete removes a blob; a missing blob is not an error.
func (s *Store) Delete(ctx context.Context, key string) error {
	if err := s.bucket.Delete(ctx, key); err != nil && gcerrors.Code(err) != gcerrors.NotFound {
		return fmt.Errorf("delete blob: %w", err)
	}
	return nil
}

// Count returns the number of stored files.
func (s *Store) Count(ctx context.Context) (int, error) {
	n := 0
	for it := s.bucket.List(nil); ; n++ {
		if _, err := it.Next(ctx); errors.Is(err, io.EOF) {
			return n, nil
		} else if err != nil {
			return 0, fmt.Errorf("list blobs: %w", err)
		}
	}
}
