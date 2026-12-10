package gotd

import (
	"context"
	"errors"
	"testing"

	"github.com/gotd/td/tg"

	teleboxtelegram "github.com/Acacia415/TeleBox-Go/internal/telegram"
)

type testProfilePhotoSource struct {
	photo *tg.Photo
	ok    bool
	err   error
}

func (testProfilePhotoSource) InputPeer() tg.InputPeerClass {
	return &tg.InputPeerUser{UserID: 42, AccessHash: 123}
}

func (s testProfilePhotoSource) Photo(context.Context) (*tg.Photo, bool, error) {
	return s.photo, s.ok, s.err
}

func TestProfilePhotoUsesVisiblePhotoWhenHistoryUnavailable(t *testing.T) {
	for name, source := range map[string]testProfilePhotoSource{
		"empty history":        {},
		"no downloadable size": {photo: &tg.Photo{ID: 9}, ok: true},
	} {
		t.Run(name, func(t *testing.T) {
			location, err := profilePhotoLocation(context.Background(), source, 99)
			if err != nil {
				t.Fatal(err)
			}
			photo, ok := location.(*tg.InputPeerPhotoFileLocation)
			if !ok || photo.PhotoID != 99 || !photo.Big {
				t.Fatalf("visible photo location = %#v", location)
			}
			peer, ok := photo.Peer.(*tg.InputPeerUser)
			if !ok || peer.UserID != 42 || peer.AccessHash != 123 {
				t.Fatalf("visible photo peer = %#v", photo.Peer)
			}
		})
	}
}

func TestProfilePhotoKeepsFullSizeAndPreservesErrors(t *testing.T) {
	ctx := context.Background()
	location, err := profilePhotoLocation(ctx, testProfilePhotoSource{
		ok: true,
		photo: &tg.Photo{ID: 9, AccessHash: 12, Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "s", W: 80, H: 80},
			&tg.PhotoSize{Type: "x", W: 640, H: 640},
		}},
	}, 99)
	if err != nil {
		t.Fatal(err)
	}
	full, ok := location.(*tg.InputPhotoFileLocation)
	if !ok || full.ID != 9 || full.ThumbSize != "x" {
		t.Fatalf("full photo location = %#v", location)
	}
	if _, err := profilePhotoLocation(ctx, testProfilePhotoSource{}, 0); !errors.Is(err, teleboxtelegram.ErrMediaNotFound) {
		t.Fatalf("missing photo error = %v", err)
	}
	want := errors.New("photo request failed")
	if _, err := profilePhotoLocation(ctx, testProfilePhotoSource{err: want}, 99); !errors.Is(err, want) {
		t.Fatalf("photo request error = %v", err)
	}
}
