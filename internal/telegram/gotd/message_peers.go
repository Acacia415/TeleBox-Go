package gotd

import (
	"context"
	"fmt"

	"github.com/gotd/td/tg"
)

func (c *Client) readMessageBatch(
	ctx context.Context, peer tg.InputPeerClass, ids []int,
) ([]tg.MessageClass, error) {
	input := make([]tg.InputMessageClass, 0, len(ids))
	for _, id := range ids {
		input = append(input, &tg.InputMessageID{ID: id})
	}
	var (
		channel tg.InputChannelClass
		result  tg.MessagesMessagesClass
		err     error
	)
	switch value := peer.(type) {
	case *tg.InputPeerChannel:
		channel = &tg.InputChannel{ChannelID: value.ChannelID, AccessHash: value.AccessHash}
	case *tg.InputPeerChannelFromMessage:
		channel = &tg.InputChannelFromMessage{
			Peer: value.Peer, MsgID: value.MsgID, ChannelID: value.ChannelID,
		}
	}
	if channel != nil {
		result, err = c.peers.API().ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{Channel: channel, ID: input})
	} else {
		result, err = c.peers.API().MessagesGetMessages(ctx, input)
	}
	if err != nil {
		return nil, err
	}
	return c.cacheMessageBatch(ctx, peer, result)
}

func (c *Client) cacheMessageBatch(
	ctx context.Context, peer tg.InputPeerClass, result tg.MessagesMessagesClass,
) ([]tg.MessageClass, error) {
	modified, ok := result.AsModified()
	if !ok {
		return nil, nil
	}
	// Keep response entities before converting messages to the portable form.
	// Otherwise a reply author may be known only by ID after a restart.
	if err := c.peers.Apply(ctx, modified.GetUsers(), modified.GetChats()); err != nil {
		return nil, fmt.Errorf("cache message peers: %w", err)
	}
	entities := tg.Entities{
		Users: make(map[int64]*tg.User), Chats: make(map[int64]*tg.Chat),
		Channels: make(map[int64]*tg.Channel),
	}
	for _, user := range modified.GetUsers() {
		if value, ok := user.(*tg.User); ok {
			entities.Users[value.ID] = value
		}
	}
	for _, chat := range modified.GetChats() {
		switch value := chat.(type) {
		case *tg.Chat:
			entities.Chats[value.ID] = value
		case *tg.Channel:
			entities.Channels[value.ID] = value
		}
	}
	c.cacheEntities(entities)
	messages := modified.GetMessages()
	c.cacheMessageAuthors(peer, messages)
	return messages, nil
}

func (c *Client) cacheMessageAuthors(peer tg.InputPeerClass, messages []tg.MessageClass) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peerCache == nil {
		c.peerCache = make(map[int64]tg.InputPeerClass)
	}
	for _, message := range messages {
		raw, ok := message.(*tg.Message)
		if !ok || raw.ID <= 0 {
			continue
		}
		author, ok := raw.FromID.(*tg.PeerUser)
		if !ok || author.UserID <= 0 {
			continue
		}
		if author.UserID == c.selfID {
			c.peerCache[author.UserID] = &tg.InputPeerSelf{}
			continue
		}
		switch cached := c.peerCache[author.UserID].(type) {
		case *tg.InputPeerUser:
			if cached.AccessHash != 0 {
				continue
			}
		case *tg.InputPeerSelf:
			continue
		}
		// Min users need the context where they were seen; a zero access hash
		// cannot be substituted for an InputUserFromMessage reference.
		c.peerCache[author.UserID] = &tg.InputPeerUserFromMessage{
			Peer: peer, MsgID: raw.ID, UserID: author.UserID,
		}
	}
}
