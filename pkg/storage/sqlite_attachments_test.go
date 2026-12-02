package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestAttachmentMigrationFromVersionFive(t *testing.T) {
	for _, tc := range []struct {
		name               string
		hasAttachmentTable bool
	}{
		{name: "before attachments"},
		{name: "early attachment build", hasAttachmentTable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := storeDir(t)
			db, err := sql.Open("sqlite", filepath.Join(dir, DBFile)+dsnParams)
			if err != nil {
				t.Fatal(err)
			}
			old := &sqlStore{db: db}
			defer old.Close()
			if err := old.withTx(func(tx *sql.Tx) error {
				for _, migration := range sqliteMigrations[:5] {
					if err := migration(tx); err != nil {
						return err
					}
				}
				for _, stmt := range []string{
					`INSERT INTO conversations (id, kind, name) VALUES ('c1', 'channel', 'legacy')`,
					`INSERT INTO members (conversation_id, user_id) VALUES ('c1', 'u1')`,
					`INSERT INTO messages (id, conversation_id, seq, author_id, body) VALUES ('m1', 'c1', 1, 'u1', 'old text')`,
					`INSERT INTO conversation_seq (conversation_id, next_seq) VALUES ('c1', 2)`,
					`PRAGMA user_version = 5`,
				} {
					if _, err := tx.Exec(stmt); err != nil {
						return err
					}
				}
				if tc.hasAttachmentTable {
					if err := addMessageAttachments(tx); err != nil {
						return err
					}
					_, err := tx.Exec(`INSERT INTO message_attachments (message_id, author_id, name, size, content_type, data)
						VALUES ('m1', 'u1', 'first.txt', 1, 'text/plain', X'41')`)
					return err
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}

			st, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			history, _, err := st.MessagesBefore("c1", 0, 10)
			if err != nil || len(history) != 1 || history[0].Body != "old text" ||
				(history[0].Attachment != nil) != tc.hasAttachmentTable {
				t.Fatalf("history after migration: %+v, %v", history, err)
			}
			if tc.hasAttachmentTable {
				if data, err := st.AttachmentData("m1"); err != nil || string(data) != "A" {
					t.Fatalf("existing attachment after migration: %q, %v", data, err)
				}
			}
			text := Message{ID: "m2", ConversationID: "c1", AuthorID: "u1", Body: "new text", ClientMsgID: "send-1"}
			if msg, err := st.AppendMessage(text); err != nil || msg.Seq != 2 {
				t.Fatalf("ordinary send after migration: %+v, %v", msg, err)
			}
			catalog, err := st.ConversationCatalog("u1")
			if err != nil || len(catalog) != 1 || catalog[0].LastMessage != text.Body {
				t.Fatalf("conversation list after migration: %+v, %v", catalog, err)
			}
		})
	}
}

func TestAttachmentQuotaIsAtomicAndRetainedOnDelete(t *testing.T) {
	st, _ := newTestStore(t)
	if err := st.CreateConversation(Conversation{ID: "c1", Kind: "channel", Name: "general"}); err != nil {
		t.Fatal(err)
	}
	data := []byte("test")
	first := Message{ID: "m1", ConversationID: "c1", AuthorID: "u1", ClientMsgID: "client1",
		Attachment: &Attachment{Name: "test.txt", Size: int64(len(data)), Type: "text/plain"}}
	stored, err := st.AppendAttachmentMessage(first, data, 4)
	if err != nil {
		t.Fatal(err)
	}
	retry := first
	retry.ID = "retry"
	if retried, err := st.AppendAttachmentMessage(retry, data, 4); err != nil || retried.ID != first.ID {
		t.Fatalf("retry: %v, %v", retried, err)
	}
	second := first
	second.ID, second.ClientMsgID = "m2", "client2"
	if _, err := st.AppendAttachmentMessage(second, data, 4); !errors.Is(err, ErrAttachmentQuota) {
		t.Fatalf("over-quota attachment: %v", err)
	}
	if _, err := st.MessageByID(second.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("over-quota message should not exist: %v", err)
	}
	stored.Deleted = true
	if err := st.UpdateMessage(stored); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AttachmentData(stored.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted attachment: %v", err)
	}
	if used, err := st.AttachmentUsage("u1", AttachmentDay(Now())); err != nil || used != 4 {
		t.Fatalf("usage after deletion and retry: %d, %v", used, err)
	}
	if _, err := st.AppendAttachmentMessage(second, data, 4); !errors.Is(err, ErrAttachmentQuota) {
		t.Fatalf("deletion refunded the daily quota: %v", err)
	}
	if _, err := st.(*sqlStore).db.Exec(`UPDATE attachment_daily_usage SET day = day - 1`); err != nil {
		t.Fatal(err)
	}
	next, err := st.AppendAttachmentMessage(second, data, 4)
	if err != nil || next.Seq != 2 {
		t.Fatalf("second attachment: sequence %d, error %v", next.Seq, err)
	}
}

func TestAttachmentRetentionPurgesBytesAndKeepsHistory(t *testing.T) {
	st, _ := newTestStore(t)
	if hours, err := st.AttachmentRetentionHours(); err != nil || hours != DefaultAttachmentRetentionHours {
		t.Fatalf("default retention: %d, %v", hours, err)
	}
	if err := st.CreateConversation(Conversation{ID: "c1", Kind: "channel", Name: "general"}); err != nil {
		t.Fatal(err)
	}
	send := func(id string) Message {
		t.Helper()
		msg, err := st.AppendAttachmentMessage(Message{ID: id, AuthorID: "u1", ConversationID: "c1",
			Attachment: &Attachment{Name: "test.txt", Size: 4, Type: "text/plain"}}, []byte("test"), 20)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	before := Now()
	first := send("m1")
	if expires := first.Attachment.ExpiresAt; expires < before+24*3600000 || expires > Now()+24*3600000 {
		t.Fatalf("unexpected default expiration: %+v", first)
	}
	if err := st.SetAttachmentRetentionHours(1, AuditEntry{ActorID: "admin"}); err != nil {
		t.Fatal(err)
	}
	before = Now()
	second := send("m2")
	if expires := second.Attachment.ExpiresAt; expires < before+3600000 || expires > Now()+3600000 {
		t.Fatalf("unexpected configured expiration: %+v", second)
	}
	old, err := st.MessageByID(first.ID)
	if err != nil || old.Attachment == nil || old.Attachment.ExpiresAt != first.Attachment.ExpiresAt {
		t.Fatalf("policy change altered the existing expiration: %+v, %v", old, err)
	}
	if _, err := st.(*sqlStore).db.Exec(`UPDATE message_attachments SET expires_at = ? WHERE message_id = ?`, Now()-1, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AttachmentData(second.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired attachment accessible before cleanup: %v", err)
	}
	if err := st.PurgeExpiredAttachments(Now()); err != nil {
		t.Fatal(err)
	}
	var bytes, purged int
	if err := st.(*sqlStore).db.QueryRow(`SELECT length(data), purged FROM message_attachments WHERE message_id = ?`, second.ID).
		Scan(&bytes, &purged); err != nil || bytes != 0 || purged != 1 {
		t.Fatalf("expired payload still retained: bytes %d, purged %d, %v", bytes, purged, err)
	}
	msg, err := st.MessageByID(second.ID)
	if err != nil || msg.Deleted || msg.Attachment == nil || msg.Attachment.Name != "test.txt" {
		t.Fatalf("expired attachment history: %+v, %v", msg, err)
	}
	if used, err := st.AttachmentUsage("u1", AttachmentDay(Now())); used != 8 || err != nil {
		t.Fatalf("expiry refunded daily upload usage: %d, %v", used, err)
	}
}
