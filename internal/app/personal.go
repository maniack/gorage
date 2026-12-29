package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
)

// DeleteListing erases the caller's listing with its photos (DESIGN §2,
// "Personal data rights"). ErrConflict while it is reserved or reported.
func (s *Photos) DeleteListing(ctx context.Context, p Principal, id int64) error {
	l, err := s.listings.Get(ctx, p, id)
	if err != nil {
		return err
	}
	if !l.IsMine {
		return ErrForbidden
	}
	keys, err := s.db.DeleteListing(ctx, id, s.now())
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return lockedConflict(err)
	}
	for _, key := range keys {
		s.removeBlobs(ctx, key)
	}
	return nil
}

// Export collects everything kept about the caller. write then makes the
// archive: data.json and the photos.
func (s *Photos) Export(ctx context.Context, p Principal) (write func(io.Writer) error, err error) {
	data, err := s.db.PersonalData(ctx, p.User.ID)
	if err != nil {
		return nil, err
	}
	doc, err := json.MarshalIndent(data.Sections, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode export: %w", err)
	}
	return func(w io.Writer) error {
		z := zip.NewWriter(w)
		f, err := z.CreateHeader(&zip.FileHeader{Name: "data.json", Method: zip.Deflate, Modified: s.now()})
		if err != nil {
			return fmt.Errorf("write export: %w", err)
		}
		if _, err := f.Write(doc); err != nil {
			return fmt.Errorf("write export: %w", err)
		}
		if data.AvatarKey != nil {
			if err := s.addFile(ctx, z, "avatar.jpg", *data.AvatarKey); err != nil {
				return err
			}
		}
		for _, ph := range data.Photos {
			if err := s.addFile(ctx, z, ph.File, blobPath(ph.BlobKey, SizeFull)); err != nil {
				return err
			}
		}
		if err := z.Close(); err != nil {
			return fmt.Errorf("write export: %w", err)
		}
		return nil
	}, nil
}

func (s *Photos) addFile(ctx context.Context, z *zip.Writer, name, key string) error {
	body, _, err := s.blobs.Open(ctx, key)
	if errors.Is(err, media.ErrNotFound) {
		return nil // deleted meanwhile
	}
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: s.now()}) // JPEG does not compress
	if err != nil {
		return fmt.Errorf("write export: %w", err)
	}
	if _, err := io.Copy(f, body); err != nil {
		return fmt.Errorf("write export: %w", err)
	}
	return nil
}
