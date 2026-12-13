package eat

import (
	"bytes"
	"context"
	"image/color"
	"image/png"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Acacia415/TeleBox-Go/internal/command"
	"github.com/Acacia415/TeleBox-Go/internal/service"
	"github.com/Acacia415/TeleBox-Go/internal/telegram"
)

type senderOnlyTestTelegram struct {
	*builtinTestTelegram
	t *testing.T
}

func (c senderOnlyTestTelegram) GetMessages(context.Context, int64, []int) ([]telegram.Message, error) {
	c.t.Fatal("sender-only templates must not fetch a reply or target avatar")
	return nil, nil
}

func TestJXUsesOnlySenderWithOrWithoutReply(t *testing.T) {
	for _, useMedia := range []bool{false, true} {
		for _, replyID := range []int{0, 5} {
			t.Run(map[bool]string{false: "eat", true: "eat2"}[useMedia]+map[int]string{0: "/direct", 5: "/reply"}[replyID], func(t *testing.T) {
				self := color.NRGBA{R: 255, A: 255}
				client := senderOnlyTestTelegram{
					builtinTestTelegram: &builtinTestTelegram{avatars: map[int64][]byte{1: solidAvatar(t, self)}},
					t:                   t,
				}
				root := t.TempDir()
				p := New(service.Container{AssetsDir: root, Telegram: client})
				p.workDir = filepath.Join(root, "work")
				ctx := context.Background()
				if err := p.Start(ctx); err != nil {
					t.Fatal(err)
				}
				if err := p.handle(ctx, command.Request{
					Args: []string{"JX"}, Prefix: "-",
					Message: telegram.Message{ID: 7, ChatID: 4, SenderID: 1, ReplyToID: replyID, Outgoing: true},
				}, useMedia); err != nil {
					t.Fatal(err)
				}
				if len(client.uploads) != 1 || !slices.Equal(client.photos, []int64{1}) {
					t.Fatalf("uploads = %v, photos = %v, notices = %v", client.uploads, client.photos, client.notices)
				}
				if client.uploads[0].ReplyToID != replyID || client.uploads[0].Kind != telegram.MediaSticker {
					t.Fatalf("unexpected upload: %+v", client.uploads[0])
				}
				result := client.images[0]
				if got := color.NRGBAModel.Convert(result.At(383, 140)); got != self {
					t.Fatalf("sender avatar pixel = %v, want %v", got, self)
				}
				baseBytes, err := builtinAssets.ReadFile("builtin/jiaoxie.png")
				if err != nil {
					t.Fatal(err)
				}
				base, err := png.Decode(bytes.NewReader(baseBytes))
				if err != nil {
					t.Fatal(err)
				}
				for _, point := range [][2]int{{148, 282}, {220, 405}, {454, 474}} {
					got := color.NRGBAModel.Convert(result.At(point[0], point[1]))
					want := color.NRGBAModel.Convert(base.At(point[0], point[1]))
					if got != want {
						t.Fatalf("left character, caption or cleaned corner changed at %v: %v != %v", point, got, want)
					}
				}
			})
		}
	}
}

func TestNoReplyListsTemplatesThatNeedATarget(t *testing.T) {
	for _, key := range []string{"kj", "stamp"} {
		t.Run(key, func(t *testing.T) {
			client := senderOnlyTestTelegram{builtinTestTelegram: &builtinTestTelegram{}, t: t}
			p := New(service.Container{Telegram: client})
			p.cfg.Entries = builtinEntries()
			p.cfg.Entries["stamp"] = entry{Name: "stamp", URL: "stamp.png", Stamp: &stamp{}}
			if err := p.handle(context.Background(), command.Request{
				Args: []string{key}, Prefix: "-", Message: telegram.Message{ID: 7, ChatID: 4, SenderID: 1},
			}, false); err != nil {
				t.Fatal(err)
			}
			if len(client.uploads) != 0 || len(client.photos) != 0 || len(client.notices) != 1 {
				t.Fatalf("uploads = %v, photos = %v, notices = %v", client.uploads, client.photos, client.notices)
			}
		})
	}
}
