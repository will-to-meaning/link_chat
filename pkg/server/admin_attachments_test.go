package server

import (
	"database/sql"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"testing"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func TestAdminAttachmentPolicy(t *testing.T) {
	hs, srv, admin, _ := adminFixture(t)
	path := "/admin/api/attachment-policy"
	if status, body := admin.get(path); status != http.StatusOK || body["retention_hours"] != float64(24) {
		t.Fatalf("default attachment policy: %d %v", status, body)
	}
	if status, body := admin.post(path, attachmentPolicy{RetentionHours: 721}); status != http.StatusBadRequest {
		t.Fatalf("invalid retention: %d %v", status, body)
	}
	if status, body := admin.post(path, attachmentPolicy{RetentionHours: 48}); status != http.StatusOK ||
		body["retention_hours"] != float64(48) {
		t.Fatalf("update retention: %d %v", status, body)
	}
	observerID := makeUser(t, hs, "observer")
	if err := srv.st.SetUserPerms(observerID, []string{PermStatsView}); err != nil {
		t.Fatal(err)
	}
	observer := newAdminClient(t, hs)
	if status, body := observer.login("observer"); status != http.StatusOK {
		t.Fatalf("observer login: %d %v", status, body)
	}
	if status, body := observer.post(path, attachmentPolicy{RetentionHours: 1}); status != http.StatusForbidden {
		t.Fatalf("unauthorized update: %d %v", status, body)
	}
	if status, body := observer.get("/admin/api/server-settings"); status != http.StatusForbidden {
		t.Fatalf("unauthorized settings read: %d %v", status, body)
	}
	if hours, err := srv.st.AttachmentRetentionHours(); err != nil || hours != 48 {
		t.Fatalf("stored retention hours: %d, %v", hours, err)
	}
	status, settings := admin.get("/admin/api/server-settings")
	startup, _ := settings["startup"].(map[string]any)
	attachment, _ := settings["attachment"].(map[string]any)
	if status != http.StatusOK || startup["listen"] != srv.cfg.Listen ||
		startup["admin_enabled"] != true || attachment["retention_hours"] != float64(48) {
		t.Fatalf("effective server settings: %d %v", status, settings)
	}
}

func TestAdminDownloadDMAttachmentChecksScopeExpiryAndAudit(t *testing.T) {
	hs, srv, _, _ := adminFixture(t)
	viewerID := makeUser(t, hs, "reviewer")
	if err := srv.st.SetUserPerms(viewerID, []string{PermChatView}); err != nil {
		t.Fatal(err)
	}
	viewer := newAdminClient(t, hs)
	if status, body := viewer.login("reviewer"); status != http.StatusOK {
		t.Fatalf("viewer login: %d %v", status, body)
	}
	a, b := makeUser(t, hs, "sender"), makeUser(t, hs, "recipient")
	for _, cv := range []storage.Conversation{
		{ID: "dm-one", Kind: protocol.KindDM, MemberIDs: []string{a, b}},
		{ID: "dm-other", Kind: protocol.KindDM, MemberIDs: []string{a, viewerID}},
		{ID: "channel-one", Kind: protocol.KindChannel, Name: "channel"},
	} {
		if err := srv.st.CreateConversation(cv); err != nil {
			t.Fatal(err)
		}
	}
	const filename, file = "私聊 文件.txt", "test data"
	for _, msg := range []storage.Message{
		{ID: "private-file", ConversationID: "dm-one"},
		{ID: "channel-file", ConversationID: "channel-one"},
	} {
		msg.AuthorID = a
		msg.Attachment = &storage.Attachment{Name: filename, Size: int64(len(file)), Type: "text/plain"}
		if _, err := srv.st.AppendAttachmentMessage(msg, []byte(file), protocol.StandardAttachmentDailyBytes); err != nil {
			t.Fatal(err)
		}
	}
	path := "/admin/api/conversations/dm-one/attachments/private-file"
	if status, body := newAdminClient(t, hs).get(path); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated download: %d %v", status, body)
	}
	if status, body := viewer.get("/admin/api/conversations/dm-other/attachments/private-file"); status != http.StatusNotFound {
		t.Fatalf("cross-conversation download: %d %v", status, body)
	}
	if status, body := viewer.get("/admin/api/conversations/channel-one/attachments/channel-file"); status != http.StatusNotFound {
		t.Fatalf("channel download through DM endpoint: %d %v", status, body)
	}
	res, err := viewer.hc.Get(hs.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(res.Body)
	_ = res.Body.Close()
	disposition, params, headerErr := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
	if res.StatusCode != http.StatusOK || readErr != nil || string(data) != file ||
		headerErr != nil || disposition != "attachment" || params["filename"] != filename ||
		res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("private attachment response: %d %q %v %v %v", res.StatusCode, data, res.Header, readErr, headerErr)
	}
	res, err = viewer.hc.Get(hs.URL + path + "?preview=1")
	if err != nil {
		t.Fatal(err)
	}
	data, readErr = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || readErr != nil || string(data) != file ||
		res.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("attachment preview: %d %q %v %v", res.StatusCode, data, res.Header, readErr)
	}
	previewAudit, err := srv.st.ListAudit(storage.AuditFilter{ActorID: viewerID, Action: "preview_dm_attachment"})
	if err != nil || len(previewAudit) != 1 || previewAudit[0].Target != "dm-one" {
		t.Fatalf("preview audit: %+v, %v", previewAudit, err)
	}

	// Advance the stored expiry to test the server's exact download boundary.
	db, err := sql.Open("sqlite", filepath.Join(srv.cfg.DataDir, storage.DBFile)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE message_attachments SET expires_at = ? WHERE message_id = 'private-file'`, storage.Now()-1)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if status, body := viewer.get(path); status != http.StatusGone || code(body) != protocol.CodeAttachmentExpired {
		t.Fatalf("expired download: %d %v", status, body)
	}
	if status, body := viewer.get(path + "?preview=1"); status != http.StatusGone || code(body) != protocol.CodeAttachmentExpired {
		t.Fatalf("expired preview: %d %v", status, body)
	}
	audit, err := srv.st.ListAudit(storage.AuditFilter{ActorID: viewerID, Action: "download_dm_attachment"})
	if err != nil || len(audit) != 1 || audit[0].Target != "dm-one" || audit[0].Detail["message_id"] != "private-file" {
		t.Fatalf("download audit: %+v, %v", audit, err)
	}
}
