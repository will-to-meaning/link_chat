package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	chatclient "link-chat/pkg/client"
	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func TestAttachmentUploadHistoryAndDownloadAuthorization(t *testing.T) {
	hs, srv := testServer(t)
	alice := dial(t, hs)
	sender := alice.register("alice", "correct horse battery")
	bob := dial(t, hs)
	recipient := bob.register("bob", "correct horse battery")
	var room protocol.Conversation
	alice.callOK(protocol.OpChannelCreate, protocol.ChannelCreateReq{Name: "attachments", Visibility: "public"}, &room)
	ref := protocol.ConversationRef{ConversationID: room.ID}
	bob.callOK(protocol.OpChannelJoin, ref, nil)

	tr := chatclient.NewTransport("ws" + strings.TrimPrefix(hs.URL, "http") + "/ws")
	ctx := context.Background()
	png := []byte("\x89PNG\r\n\x1a\nimage data")
	part := protocol.Attachment{Name: "我的 截图.png", Size: int64(len(png))}
	req := protocol.SendMessageReq{ConversationID: room.ID, Body: "caption", ClientMsgID: "attachment-1"}
	message, err := tr.UploadAttachment(ctx, sender.Token, req, part, bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if message.Attachment == nil || message.Attachment.Name != part.Name ||
		message.Attachment.Size != part.Size || message.Attachment.Type != "image/png" {
		t.Fatalf("unexpected attachment: %+v", message.Attachment)
	}
	gotEvent := bob.waitEvent(protocol.EvMessage, 3*time.Second)
	var event protocol.MessageEvent
	if err := protocol.DecodePayload(gotEvent.Data, &event); err != nil || event.Message.ID != message.ID {
		t.Fatalf("attachment broadcast: %+v, %v", event, err)
	}

	retried, err := tr.UploadAttachment(ctx, sender.Token, req, part, bytes.NewReader(png))
	if err != nil || retried.ID != message.ID {
		t.Fatalf("upload retry: %+v, %v", retried, err)
	}
	var history protocol.HistoryRes
	bob.callOK(protocol.OpMessageHistory, protocol.HistoryReq{ConversationID: room.ID}, &history)
	count := 0
	for _, m := range history.Messages {
		if m.ID == message.ID {
			count++
			if m.Attachment == nil || m.Body != req.Body {
				t.Fatalf("history lost attachment or caption: %+v", m)
			}
		}
	}
	if count != 1 {
		t.Fatalf("attachment appears %d times in history", count)
	}

	var downloaded bytes.Buffer
	if err := tr.DownloadAttachment(ctx, recipient.Token, message.ID, part.Size, &downloaded); err != nil ||
		!bytes.Equal(downloaded.Bytes(), png) {
		t.Fatalf("downloaded %q, error %v", downloaded.Bytes(), err)
	}
	requireAttachmentError(t, tr.DownloadAttachment(ctx, "", message.ID, part.Size, &downloaded), protocol.CodeUnauthorized)
	bob.callOK(protocol.OpChannelLeave, ref, nil)
	requireAttachmentError(t, tr.DownloadAttachment(ctx, recipient.Token, message.ID, part.Size, &downloaded), protocol.CodeForbidden)
	_, err = tr.UploadAttachment(ctx, recipient.Token, req, part, bytes.NewReader(png))
	requireAttachmentError(t, err, protocol.CodeForbidden)

	alice.callOK(protocol.OpMessageDelete, protocol.DeleteMessageReq{MessageID: message.ID}, nil)
	requireAttachmentError(t, tr.DownloadAttachment(ctx, sender.Token, message.ID, part.Size, &downloaded), protocol.CodeMessageNotFound)
	if _, err := srv.st.AttachmentData(message.ID); err == nil {
		t.Fatal("deleting the message left attachment bytes in storage")
	}
}

func TestAttachmentRejectsOversizeAndAcceptsEmptyFile(t *testing.T) {
	hs, srv := testServer(t)
	alice := dial(t, hs)
	sender := alice.register("alice", "correct horse battery")
	var room protocol.Conversation
	alice.callOK(protocol.OpChannelCreate, protocol.ChannelCreateReq{Name: "attachments"}, &room)
	tr := chatclient.NewTransport("ws" + strings.TrimPrefix(hs.URL, "http") + "/ws")
	ctx := context.Background()
	req := protocol.SendMessageReq{ConversationID: room.ID, ClientMsgID: "empty"}

	oversize := httptest.NewRequest("POST", "/attachments/"+room.ID, nil)
	oversize.ContentLength = protocol.MaxAttachmentBytes + 1
	oversize.Header.Set("Authorization", "Bearer "+sender.Token)
	oversize.Header.Set("Link-Chat-Filename", "ZW1wdHkudHh0")
	oversize.Header.Set("Link-Chat-Message-ID", req.ClientMsgID)
	// Exercise the advertised limit without transferring a large buffer.
	response := httptest.NewRecorder()
	srv.Handler().ServeHTTP(response, oversize)
	if response.Code != 413 || !strings.Contains(response.Body.String(), protocol.CodeAttachmentTooLarge) {
		t.Fatalf("oversize upload status %d, body %s", response.Code, response.Body)
	}

	message, err := tr.UploadAttachment(ctx, sender.Token, req, protocol.Attachment{Name: "empty.txt"}, bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err := tr.DownloadAttachment(ctx, sender.Token, message.ID, 0, &got); err != nil || got.Len() != 0 {
		t.Fatalf("empty attachment download: %v, size %d", err, got.Len())
	}
}

func TestAttachmentUploadLimitByVIP(t *testing.T) {
	hs, srv := testServer(t)
	alice := dial(t, hs)
	sender := alice.register("alice", "correct horse battery")
	var room protocol.Conversation
	alice.callOK(protocol.OpChannelCreate, protocol.ChannelCreateReq{Name: "attachments"}, &room)
	tr := chatclient.NewTransport("ws" + strings.TrimPrefix(hs.URL, "http") + "/ws")
	ctx := context.Background()
	data := make([]byte, protocol.MaxAttachmentBytes)
	send := func(id string, size int) (protocol.Message, error) {
		req := protocol.SendMessageReq{ConversationID: room.ID, ClientMsgID: id}
		part := protocol.Attachment{Name: "data.bin", Size: int64(size)}
		return tr.UploadAttachment(ctx, sender.Token, req, part, bytes.NewReader(data[:size]))
	}

	if _, err := send("standard-limit", protocol.StandardAttachmentBytes); err != nil {
		t.Fatal(err)
	}
	var quota protocol.AttachmentQuotaStatus
	alice.callOK(protocol.OpAttachmentQuota, nil, &quota)
	if quota.Limit != protocol.StandardAttachmentDailyBytes || quota.Remaining != protocol.StandardAttachmentBytes {
		t.Fatalf("standard daily quota after upload: %+v", quota)
	}
	_, err := send("standard-too-large", protocol.StandardAttachmentBytes+1)
	requireAttachmentError(t, err, protocol.CodeVIPRequired)

	// Omitting Content-Length must not bypass the standard tier's cap.
	chunked := httptest.NewRequest(http.MethodPost, "/attachments/"+room.ID,
		bytes.NewReader(data[:protocol.StandardAttachmentBytes+1]))
	chunked.ContentLength = -1
	chunked.Header.Set("Authorization", "Bearer "+sender.Token)
	chunked.Header.Set("Link-Chat-Filename", "ZGF0YS5iaW4")
	chunked.Header.Set("Link-Chat-Message-ID", "chunked")
	response := httptest.NewRecorder()
	srv.Handler().ServeHTTP(response, chunked)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), protocol.CodeVIPRequired) {
		t.Fatalf("chunked upload status %d, body %s", response.Code, response.Body)
	}

	results := make(chan error, 2)
	for _, id := range []string{"last-slot-a", "last-slot-b"} {
		go func() {
			_, err := send(id, protocol.StandardAttachmentBytes)
			results <- err
		}()
	}
	successes := 0
	for range 2 {
		if err := <-results; err == nil {
			successes++
		} else {
			requireAttachmentError(t, err, protocol.CodeAttachmentDailyQuota)
		}
	}
	if successes != 1 {
		t.Fatalf("same-account concurrent quota: %d uploads succeeded", successes)
	}
	alice.callOK(protocol.OpAttachmentQuota, nil, &quota)
	if quota.Remaining != 0 {
		t.Fatalf("standard daily quota exhausted: %+v", quota)
	}

	if _, err := srv.st.ChangeVIP(sender.User.ID, "attachment-grant", 60, false, storage.AuditEntry{}); err != nil {
		t.Fatal(err)
	}
	msg, err := send("vip-limit", protocol.MaxAttachmentBytes)
	if err != nil || msg.Attachment == nil || msg.Attachment.Size != protocol.MaxAttachmentBytes {
		t.Fatalf("VIP upload at limit: %+v, %v", msg, err)
	}
	alice.callOK(protocol.OpAttachmentQuota, nil, &quota)
	if quota.Limit != protocol.VIPAttachmentDailyBytes ||
		quota.Remaining != quota.Limit-protocol.StandardAttachmentDailyBytes-protocol.MaxAttachmentBytes {
		t.Fatalf("VIP daily quota after upgrade and upload: %+v", quota)
	}
	if _, err := srv.st.ChangeVIP(sender.User.ID, "attachment-revoke", 0, true, storage.AuditEntry{}); err != nil {
		t.Fatal(err)
	}
	_, err = send("vip-ended", protocol.StandardAttachmentBytes+1)
	requireAttachmentError(t, err, protocol.CodeVIPRequired)
	if err := tr.DownloadAttachment(ctx, sender.Token, msg.ID, msg.Attachment.Size, io.Discard); err != nil {
		t.Fatalf("download after VIP ended: %v", err)
	}
}

func requireAttachmentError(t *testing.T, err error, code string) {
	t.Helper()
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != code {
		t.Fatalf("wanted %s, got %v", code, err)
	}
}
