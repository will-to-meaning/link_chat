package server

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func TestChannelLifetimeRequestsAndExpiry(t *testing.T) {
	hs, srv := testServer(t)
	alice, bob := dial(t, hs), dial(t, hs)
	alice.register("alice", "correct horse battery")
	bob.register("bob", "correct horse battery")

	alice.callOK(protocol.OpChannelCreate, protocol.ChannelCreateReq{Name: "lobby"}, nil)
	alice.callErr(protocol.OpChannelCreate, protocol.ChannelCreateReq{Name: "another"}, protocol.CodeChannelPermanentQuota)

	var private protocol.Conversation
	alice.callOK(protocol.OpChannelCreatePrivate, protocol.ChannelCreateReq{Name: "private"}, &private)
	alice.callErr(protocol.OpChannelUpdate, protocol.ChannelUpdateReq{ConversationID: private.ID,
		ChannelCreateReq: protocol.ChannelCreateReq{Name: private.Name, Visibility: protocol.ChannelPublic}}, protocol.CodeChannelPermanentQuota)
	alice.callErr(protocol.OpChannelCreate, protocol.ChannelCreateReq{Name: "invalid", TemporaryDays: 8}, protocol.CodeChannelLifetime)

	var temporary protocol.Conversation
	alice.callOK(protocol.OpChannelCreate, protocol.ChannelCreateReq{Name: "temporary", TemporaryDays: 1}, &temporary)
	if temporary.ExpiresAt-temporary.TemporarySince != (24 * time.Hour).Milliseconds() {
		t.Fatalf("unexpected duration: %+v", temporary)
	}
	permanent := 0
	alice.callErr(protocol.OpChannelUpdate, protocol.ChannelUpdateReq{ConversationID: temporary.ID,
		ChannelCreateReq: protocol.ChannelCreateReq{Name: temporary.Name, Visibility: protocol.ChannelPublic},
		LifetimeDays:     &permanent}, protocol.CodeVIPRequired)
	week := 7
	var extended protocol.Conversation
	alice.callOK(protocol.OpChannelUpdate, protocol.ChannelUpdateReq{ConversationID: temporary.ID,
		ChannelCreateReq: protocol.ChannelCreateReq{Name: temporary.Name, Visibility: protocol.ChannelPublic},
		LifetimeDays:     &week}, &extended)
	if extended.TemporarySince != temporary.TemporarySince ||
		extended.ExpiresAt-temporary.TemporarySince != (7*24*time.Hour).Milliseconds() {
		t.Fatalf("adjusting the lifetime moved its starting date: %+v", extended)
	}

	now := storage.Now()
	expired := storage.Conversation{
		ID: "c_expired", Kind: protocol.KindChannel, Name: "expired", Visibility: protocol.ChannelPublic,
		CreatedBy: temporary.CreatedBy, CreatedAt: now - (24 * time.Hour).Milliseconds() - 1,
		TemporarySince: now - (24 * time.Hour).Milliseconds() - 1, ExpiresAt: now - 1,
	}
	if err := srv.st.CreateConversation(expired); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.st.AppendMessage(storage.Message{ID: "m_expired", ConversationID: expired.ID, Body: "expired"}); err != nil {
		t.Fatal(err)
	}
	ref := protocol.ConversationRef{ConversationID: expired.ID}
	bob.callErr(protocol.OpChannelJoin, ref, protocol.CodeChannelNotFound)
	srv.reconcileChannelLifetimes()
	if _, err := srv.st.MessageByID("m_expired"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expired channel history retained: %v", err)
	}
	for _, frame := range bob.drainEvents() {
		var event protocol.EventPayload
		var got protocol.ConversationRef
		if frame.Type == protocol.TypeEvent && json.Unmarshal(frame.Payload, &event) == nil &&
			event.Name == protocol.EvChannelGone && json.Unmarshal(event.Data, &got) == nil && got == ref {
			return
		}
	}
	t.Fatal("client did not receive the expired channel removal")
}
