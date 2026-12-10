package gotd

import (
	"context"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

type messagePeerTestRPC func(bin.Encoder) bin.Encoder

func (f messagePeerTestRPC) Invoke(_ context.Context, input bin.Encoder, output bin.Decoder) error {
	var buffer bin.Buffer
	if err := f(input).Encode(&buffer); err != nil {
		return err
	}
	return output.Decode(&buffer)
}

func newMessagePeerTestClient(rpc messagePeerTestRPC, chatID int64, peer tg.InputPeerClass) *Client {
	api := tg.NewClient(rpc)
	return &Client{
		peers:     (peers.Options{}).Build(api),
		sender:    message.NewSender(api),
		selfID:    1,
		peerCache: map[int64]tg.InputPeerClass{chatID: peer},
	}
}

func TestReplyReadRestoresAuthorForProfilePhotoAfterRestart(t *testing.T) {
	for _, kind := range []string{"full", "min", "omitted"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			chatID := int64(-1000000000077)
			peer := &tg.InputPeerChannel{ChannelID: 77, AccessHash: 7700}
			calls := 0
			client := newMessagePeerTestClient(func(input bin.Encoder) bin.Encoder {
				calls++
				switch request := input.(type) {
				case *tg.ChannelsGetMessagesRequest:
					channel, ok := request.Channel.(*tg.InputChannel)
					if !ok || channel.ChannelID != 77 || channel.AccessHash != 7700 {
						t.Fatalf("channel = %#v", request.Channel)
					}
					if len(request.ID) != 1 || request.ID[0].(*tg.InputMessageID).ID != 21 {
						t.Fatalf("message IDs = %#v", request.ID)
					}
					users := []tg.UserClass{&tg.User{
						ID: 42, AccessHash: 4200, Photo: &tg.UserProfilePhoto{PhotoID: 99, DCID: 2},
					}}
					if kind == "min" {
						users = []tg.UserClass{&tg.User{ID: 42, Min: true}}
					} else if kind == "omitted" {
						users = nil
					}
					return &tg.MessagesChannelMessages{
						Messages: []tg.MessageClass{&tg.Message{
							ID: 21, PeerID: &tg.PeerChannel{ChannelID: 77}, FromID: &tg.PeerUser{UserID: 42},
						}},
						Users: users,
					}
				case *tg.UsersGetUsersRequest:
					if len(request.ID) != 1 {
						t.Fatalf("unexpected user request: %#v", request)
					}
					if kind == "full" {
						user, ok := request.ID[0].(*tg.InputUser)
						if !ok || user.UserID != 42 || user.AccessHash != 4200 {
							t.Fatalf("user access hash lost: %#v", request.ID[0])
						}
					} else {
						from, ok := request.ID[0].(*tg.InputUserFromMessage)
						if !ok || from.UserID != 42 || from.MsgID != 21 {
							t.Fatalf("user lost message context: %#v", request.ID[0])
						}
						contextPeer, ok := from.Peer.(*tg.InputPeerChannel)
						if !ok || contextPeer.ChannelID != 77 || contextPeer.AccessHash != 7700 {
							t.Fatalf("invalid message context: %#v", from.Peer)
						}
					}
					return &tg.UserClassVector{Elems: []tg.UserClass{&tg.User{
						ID: 42, AccessHash: 4200, Photo: &tg.UserProfilePhoto{PhotoID: 99, DCID: 2},
					}}}
				default:
					t.Fatalf("unexpected request %T", input)
					return nil
				}
			}, chatID, peer)
			messages, err := client.GetMessages(ctx, chatID, []int{21})
			if err != nil || len(messages) != 1 || messages[0].SenderID != 42 {
				t.Fatalf("reply messages = %#v, error = %v", messages, err)
			}
			resolved, err := client.resolveProfilePhotoPeer(ctx, 42)
			if err != nil {
				t.Fatal(err)
			}
			user, ok := resolved.(peers.User)
			if !ok || user.Raw().AccessHash != 4200 || user.Raw().Photo.(*tg.UserProfilePhoto).PhotoID != 99 {
				t.Fatalf("resolved photo peer = %#v", resolved)
			}
			if calls != 2 {
				t.Fatalf("RPC calls = %d, want 2", calls)
			}
		})
	}
}

func TestProfilePhotoResolutionUsesCachedAccessHash(t *testing.T) {
	called := false
	client := newMessagePeerTestClient(func(input bin.Encoder) bin.Encoder {
		called = true
		request, ok := input.(*tg.UsersGetUsersRequest)
		if !ok || len(request.ID) != 1 {
			t.Fatalf("unexpected request: %#v", input)
		}
		user, ok := request.ID[0].(*tg.InputUser)
		if !ok || user.UserID != 42 || user.AccessHash != 4200 {
			t.Fatalf("cached access hash lost: %#v", request.ID[0])
		}
		return &tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 42, AccessHash: 4200}}}
	}, 42, &tg.InputPeerUser{UserID: 42, AccessHash: 4200})
	if _, err := client.resolveProfilePhotoPeer(context.Background(), 42); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("cold peer manager was not resolved through cached credentials")
	}
}

func TestMinEntitiesDoNotOverwriteKnownAccessHashes(t *testing.T) {
	client := &Client{}
	client.cacheEntities(tg.Entities{
		Users:    map[int64]*tg.User{42: {ID: 42, AccessHash: 4200}},
		Channels: map[int64]*tg.Channel{77: {ID: 77, AccessHash: 7700}},
	})
	client.cacheEntities(tg.Entities{
		Users:    map[int64]*tg.User{42: {ID: 42, Min: true}, 43: {ID: 43}},
		Channels: map[int64]*tg.Channel{77: {ID: 77, Min: true}},
	})
	input, ok := client.cachedInputUser(42)
	if !ok || input.(*tg.InputUser).AccessHash != 4200 {
		t.Fatalf("known user credential overwritten: %#v", input)
	}
	if _, ok := client.cachedInputUser(43); ok {
		t.Fatal("user without credentials should not be cached as a regular input user")
	}
	channel := client.peerCache[-1000000000077].(*tg.InputPeerChannel)
	if channel.AccessHash != 7700 {
		t.Fatalf("known channel credential overwritten: %#v", channel)
	}
}

func TestReadPrivateMessageKeepsUsersAndUsesCorrectMethod(t *testing.T) {
	client := newMessagePeerTestClient(func(input bin.Encoder) bin.Encoder {
		if request, ok := input.(*tg.UsersGetUsersRequest); ok {
			user, ok := request.ID[0].(*tg.InputUser)
			if !ok || user.UserID != 42 || user.AccessHash != 4200 {
				t.Fatalf("private user credential = %#v", request.ID[0])
			}
			return &tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 42, AccessHash: 4200}}}
		}
		if _, ok := input.(*tg.MessagesGetMessagesRequest); !ok {
			t.Fatalf("private chat request = %T", input)
		}
		return &tg.MessagesMessages{
			Messages: []tg.MessageClass{&tg.Message{
				ID: 21, PeerID: &tg.PeerUser{UserID: 42}, FromID: &tg.PeerUser{UserID: 42},
			}},
			Users: []tg.UserClass{&tg.User{ID: 42, AccessHash: 4200}},
		}
	}, 42, &tg.InputPeerUser{UserID: 42, AccessHash: 4200})
	if _, err := client.GetMessages(context.Background(), 42, []int{21}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.resolveProfilePhotoPeer(context.Background(), 42); err != nil {
		t.Fatal(err)
	}
}
