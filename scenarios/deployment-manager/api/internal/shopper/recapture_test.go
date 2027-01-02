package shopper

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"deployment-manager/internal/listing"
	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func screen(t *testing.T, seed uint8) []byte {
	src := image.NewRGBA(image.Rect(0, 0, 100, 65))
	src.Set(20, 30, color.RGBA{R: seed, A: 255})
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, src))
	return b.Bytes()
}
func sessionWithScreens(t *testing.T, boot string, seed uint8) *fixture {
	f := fresh()
	f.isolation.BootID = boot
	f.observe = func(id string, o *Observation) error {
		if id == "opens" {
			for i, page := range []string{"list", "files"} {
				raw := screen(t, seed+uint8(i))
				o.Pictures[i].Checksum = fmt.Sprintf("%x", sha256.Sum256(raw))
				o.ListingFrames = append(o.ListingFrames, ramp.ListingFrame{Page: page, CaptureID: o.Pictures[i].ID, PNG: raw})
			}
		}
		return nil
	}
	return f
}
func withListing(t *testing.T) (*sql.DB, *listing.Service) {
	db := testDB(t)
	_, err := db.Exec(listing.Schema())
	require.NoError(t, err)
	return db, listing.New(db)
}
func TestWalkRefreshesOnlyGeneratedPixelsAcrossReleases(t *testing.T) {
	db, drafts := withListing(t)
	c := target
	run := func(boot string, seed uint8) {
		f := sessionWithScreens(t, boot, seed)
		s := New(db, f).WithListingRefresh(func(ctx context.Context, result *ramp.JourneyResult, frames []ramp.ListingFrame) (int, error) {
			require.True(t, f.disposed)
			return drafts.Refresh(ctx, result, frames)
		})
		r, err := s.Run(t.Context(), c)
		require.NoError(t, err)
		require.Contains(t, r.Walk.ListingNote, "pictures changed")
	}
	run("a", 1)
	current, err := drafts.Get(t.Context(), c.App)
	require.NoError(t, err)
	require.Len(t, current.Pictures, 2)
	first := current.Pictures[0].Image
	current.Pictures[0].Hidden = true
	current.Pictures[0].Captions["de"] = "Mein Text"
	replacement := current.Pictures[1].Image
	current.Pictures[1].Image = first
	current.Pictures[0], current.Pictures[1] = current.Pictures[1], current.Pictures[0]
	_, err = drafts.Save(t.Context(), *current)
	require.NoError(t, err)
	c.Version = "3"
	c.PreviousVersion = "2"
	run("b", 2)
	after, err := drafts.Get(t.Context(), c.App)
	require.NoError(t, err)
	require.Equal(t, "wide-files", after.Pictures[0].ID)
	require.Equal(t, first, after.Pictures[0].Image, "operator replacement must survive")
	require.Equal(t, "2", after.Pictures[0].Version, "manual replacement cannot acquire new version provenance")
	require.Equal(t, "3", after.Pictures[1].Version)
	require.Equal(t, replacement, after.Pictures[1].Image)
	require.True(t, after.Pictures[1].Hidden)
	require.Equal(t, "Mein Text", after.Pictures[1].Captions["de"])
	summary, err := drafts.LastCapture(t.Context(), c.App)
	require.NoError(t, err)
	require.Equal(t, 2, summary.Changed)
	run("c", 2)
	summary, err = drafts.LastCapture(t.Context(), c.App)
	require.NoError(t, err)
	require.Zero(t, summary.Changed)
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM shop_picture_sets").Scan(&n))
	require.Equal(t, 3, n)
}
func TestRefreshRefusesUnverifiedFramesAndPreservesWalkVerdict(t *testing.T) {
	for _, fault := range []string{"digest", "isolation", "action", "office", "payment", "mismatch"} {
		t.Run(fault, func(t *testing.T) {
			db, drafts := withListing(t)
			f := sessionWithScreens(t, "x", 3)
			observe := f.observe
			if fault == "isolation" {
				f.isolation.CleanBrowser = false
			}
			f.observe = func(id string, o *Observation) error {
				if err := observe(id, o); err != nil {
					return err
				}
				if id == "opens" {
					switch fault {
					case "digest":
						o.ListingFrames[0].PNG[0] = 0
					case "action":
						o.Opened = false
					case "payment":
						o.ListingFrames[1].CaptureID = "paysafter"
					case "mismatch":
						o.Pictures[1].Checksum = strings.Repeat("a", 64)
					}
				}
				return nil
			}
			s := New(db, f).WithListingRefresh(func(ctx context.Context, r *ramp.JourneyResult, images []ramp.ListingFrame) (int, error) {
				if fault == "office" {
					return 0, fmt.Errorf("human review needed")
				}
				return drafts.Refresh(ctx, r, images)
			})
			r, err := s.Run(t.Context(), target)
			require.NoError(t, err)
			if fault != "isolation" && fault != "action" {
				require.Contains(t, r.Walk.ListingNote, "Could not refresh")
				check(t, s, target, true)
			}
			d, err := drafts.Get(t.Context(), target.App)
			require.NoError(t, err)
			require.Empty(t, d.Pictures)
		})
	}
}

func TestWalkPicturesUseOnlyMatchingOriginals(t *testing.T) {
	ctx := t.Context()
	db, drafts := withListing(t)
	s := New(db, sessionWithScreens(t, "boot", 1)).WithListingRefresh(drafts.Refresh)
	result, err := s.Run(ctx, target)
	require.NoError(t, err)
	pictures, err := drafts.WalkPictures(ctx, result)
	require.NoError(t, err)
	require.Len(t, pictures, 2)
	require.Equal(t, "opensbefore", pictures[0].CaptureID)
	require.Equal(t, "opensafter", pictures[1].CaptureID)
	draft, err := drafts.Get(ctx, target.App)
	require.NoError(t, err)
	draft.Pictures = nil
	_, err = drafts.Save(ctx, *draft)
	require.NoError(t, err)
	unchanged, err := drafts.WalkPictures(ctx, result)
	require.NoError(t, err)
	require.Equal(t, pictures, unchanged)
	result.Walk.ID += "other"
	missing, err := drafts.WalkPictures(ctx, result)
	require.NoError(t, err)
	require.Empty(t, missing)
	result.Walk.ID = strings.TrimSuffix(result.Walk.ID, "other")
	result.Steps[2].Evidence[0].Redacted = false
	unsafe, err := drafts.WalkPictures(ctx, result)
	require.ErrorIs(t, err, listing.ErrInvalid)
	require.Empty(t, unsafe)
	result.Steps[2].Evidence[0].Redacted = true
	result.Steps[2].Evidence[1].Checksum = strings.Repeat("f", 64)
	unsafe, err = drafts.WalkPictures(ctx, result)
	require.ErrorIs(t, err, listing.ErrInvalid)
	require.Empty(t, unsafe)
}

func TestIncompleteDestinationLogCannotRefreshDraft(t *testing.T) {
	db, drafts := withListing(t)
	guest := loggingGuest{sessionWithScreens(t, "partial", 7)}
	s := New(db, guest).WithListingRefresh(func(ctx context.Context, r *ramp.JourneyResult, frames []ramp.ListingFrame) (int, error) {
		return drafts.Refresh(ctx, r, frames)
	})
	result, err := s.Run(t.Context(), target)
	require.NoError(t, err)
	require.Equal(t, ramp.DispositionUnavailable, result.Disposition)
	require.True(t, result.Walk.Destroyed)
	require.NotEmpty(t, result.Walk.Destinations)
	saved, err := s.Latest(t.Context(), target.App, target.Shop, target.Platform, target.Version, target.Digest)
	require.NoError(t, err)
	require.True(t, saved.Walk.DestinationsIncomplete)
	require.False(t, normalizeContacts(saved.Walk))
	draft, err := drafts.Get(t.Context(), target.App)
	require.NoError(t, err)
	require.Empty(t, draft.Pictures, "partial destination evidence must not replace listing pixels")
}
