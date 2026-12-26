package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"time"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
)

// ErrPhotoInvalid wraps a rejected upload; the message is safe to show.
type ErrPhotoInvalid struct{ Reason error }

func (e *ErrPhotoInvalid) Error() string { return e.Reason.Error() }
func (e *ErrPhotoInvalid) Unwrap() error { return e.Reason }

// Photos holds photo use cases.
type Photos struct {
	db       *store.DB
	listings *Listings
	blobs    *media.Store
	signer   PhotoSigner
	logger   *slog.Logger
	now      func() time.Time
	// Decoding a 50 MP image takes ~200 MB; bound concurrent processing.
	slots chan struct{}
}

func NewPhotos(db *store.DB, listings *Listings, blobs *media.Store, signer PhotoSigner, logger *slog.Logger) *Photos {
	return &Photos{db: db, listings: listings, blobs: blobs, signer: signer, logger: logger,
		now: func() time.Time { return time.Now().UTC() }, slots: make(chan struct{}, 2)}
}

// SetClock replaces the clock; for tests.
func (s *Photos) SetClock(now func() time.Time) { s.now = now }

// PhotoView is a photo with URLs signed for the viewer.
type PhotoView struct {
	store.Photo
	ThumbURL, FullURL string
}

func (s *Photos) view(p store.Photo, viewer int64) PhotoView {
	now := s.now()
	return PhotoView{Photo: p, ThumbURL: s.signer.URL(p.ID, SizeThumb, viewer, now), FullURL: s.signer.URL(p.ID, SizeFull, viewer, now)}
}

// CoverURL is the signed thumbnail of a feed card's first photo.
func (s *Photos) CoverURL(photoID int64, viewer int64) string {
	return s.signer.URL(photoID, SizeThumb, viewer, s.now())
}

// ViewsOf returns a listing's photos signed for viewer. The caller must have
// checked that viewer can see the listing.
func (s *Photos) ViewsOf(ctx context.Context, listingID, viewer int64) ([]PhotoView, error) {
	rows, err := s.db.Photos(ctx, listingID)
	if err != nil {
		return nil, err
	}
	out := make([]PhotoView, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.view(r, viewer))
	}
	return out, nil
}

// List returns a visible listing's photos.
func (s *Photos) List(ctx context.Context, p Principal, listingID int64) ([]PhotoView, error) {
	if _, err := s.listings.Get(ctx, p, listingID); err != nil {
		return nil, err
	}
	return s.ViewsOf(ctx, listingID, p.User.ID)
}

// editable loads the caller's own draft or active listing.
func (s *Photos) editable(ctx context.Context, p Principal, listingID int64) error {
	l, err := s.listings.Get(ctx, p, listingID)
	if err != nil {
		return err
	}
	if !l.IsMine {
		return ErrForbidden
	}
	if l.Status != store.ListingDraft && l.Status != store.ListingActive {
		return ErrConflict
	}
	return nil
}

// Add processes an upload and appends it to the listing.
func (s *Photos) Add(ctx context.Context, p Principal, listingID int64, upload io.Reader) (PhotoView, error) {
	if err := s.editable(ctx, p, listingID); err != nil {
		return PhotoView{}, err
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return PhotoView{}, ctx.Err()
	}
	img, err := media.Process(upload)
	switch {
	case errors.Is(err, media.ErrTooLarge), errors.Is(err, media.ErrTooManyPixels), errors.Is(err, media.ErrUnsupported), errors.Is(err, media.ErrCorrupt):
		return PhotoView{}, &ErrPhotoInvalid{Reason: err}
	case err != nil:
		return PhotoView{}, err
	}
	var rnd [12]byte
	_, _ = rand.Read(rnd[:]) // crypto/rand.Read never returns an error
	key := fmt.Sprintf("photos/%d/%s", listingID, hex.EncodeToString(rnd[:]))
	for size, data := range map[string][]byte{SizeThumb: img.Thumb, SizeFull: img.Full} {
		if err := s.blobs.Put(ctx, blobPath(key, size), data); err != nil {
			s.removeBlobs(ctx, key)
			return PhotoView{}, err
		}
	}
	row := store.Photo{ListingID: listingID, BlobKey: key, Width: img.Width, Height: img.Height,
		Phash: img.Hash, HadExif: img.Exif.Present, CreatedAt: s.now()}
	if img.Exif.Camera != "" {
		row.Camera = &img.Exif.Camera
	}
	if !img.Exif.TakenAt.IsZero() {
		row.TakenAt = &img.Exif.TakenAt
	}
	saved, err := s.db.AddPhoto(ctx, row)
	if err != nil {
		s.removeBlobs(ctx, key)
		err = lockedConflict(err)
		if errors.Is(err, store.ErrPhotoLimit) {
			return PhotoView{}, invalid("photo", fmt.Sprintf("a listing has at most %d photos", store.MaxPhotos))
		}
		return PhotoView{}, err
	}
	return s.view(saved, p.User.ID), nil
}

// Delete removes one of the caller's photos.
func (s *Photos) Delete(ctx context.Context, p Principal, listingID, photoID int64) error {
	if err := s.editable(ctx, p, listingID); err != nil {
		return err
	}
	deleted, err := s.db.DeletePhoto(ctx, listingID, photoID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return lockedConflict(err)
	}
	s.removeBlobs(ctx, deleted.BlobKey)
	return nil
}

// Reorder sets the display order; ids must list every photo once.
func (s *Photos) Reorder(ctx context.Context, p Principal, listingID int64, ids []int64) ([]PhotoView, error) {
	if err := s.editable(ctx, p, listingID); err != nil {
		return nil, err
	}
	if err := s.db.ReorderPhotos(ctx, listingID, ids); errors.Is(err, store.ErrNotAPermutation) {
		return nil, invalid("photo_ids", err.Error())
	} else if err != nil {
		return nil, lockedConflict(err)
	}
	return s.List(ctx, p, listingID)
}

// ServedPhoto is an open photo file.
type ServedPhoto struct {
	Body    io.ReadCloser
	Size    int64
	Expires time.Time
	ETag    string
}

// Open checks a signed request and the listing's visibility for the signed
// viewer, then opens the file. Every failure is ErrNotFound.
func (s *Photos) Open(ctx context.Context, photoID int64, size string, q url.Values) (ServedPhoto, error) {
	if size != SizeThumb && size != SizeFull {
		return ServedPhoto{}, ErrNotFound
	}
	viewer, exp, ok := s.signer.Verify(photoID, size, q, s.now())
	if !ok {
		return ServedPhoto{}, ErrNotFound
	}
	photo, err := s.db.PhotoByID(ctx, photoID)
	if errors.Is(err, store.ErrNotFound) {
		return ServedPhoto{}, ErrNotFound
	}
	if err != nil {
		return ServedPhoto{}, err
	}
	// The same SQL predicate as every listing query, for the signed viewer.
	if _, err := s.db.ListingFor(ctx, photo.ListingID, viewer); errors.Is(err, store.ErrNotFound) {
		return ServedPhoto{}, ErrNotFound
	} else if err != nil {
		return ServedPhoto{}, err
	}
	body, n, err := s.blobs.Open(ctx, blobPath(photo.BlobKey, size))
	if errors.Is(err, media.ErrNotFound) {
		return ServedPhoto{}, ErrNotFound
	}
	if err != nil {
		return ServedPhoto{}, err
	}
	return ServedPhoto{Body: body, Size: n, Expires: exp, ETag: fmt.Sprintf(`"%s-%s"`, photo.BlobKey[len("photos/"):], size)}, nil
}

func blobPath(key, size string) string { return key + "/" + size + ".jpg" }

// removeBlobs deletes a photo's files; failures leave orphans, which are
// logged rather than failing the request.
func (s *Photos) removeBlobs(ctx context.Context, key string) {
	for _, size := range []string{SizeThumb, SizeFull} {
		if err := s.blobs.Delete(context.WithoutCancel(ctx), blobPath(key, size)); err != nil {
			s.logger.WarnContext(ctx, "photo blob not deleted", "key", key, "size", size, "error", err)
		}
	}
}
