package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/views"
)

func TestAttachmentPasteSendAndSave(t *testing.T) {
	hs := startServer(t)
	scr := newTestScreen(t, 100, 30)
	dir := appTempDir(t)
	a := New(scr, Config{Server: "ws" + strings.TrimPrefix(hs.URL, "http") + "/ws",
		Theme: "ink", Language: "en"}, filepath.Join(dir, "attach.json"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = a.Run(ctx)
	}()
	defer func() { cancel(); <-done }()
	registerAndWait(t, a, ctx, "alice")
	a.mu.Lock()
	a.ui.NewPage = views.NewPageModel{Value: "files"}
	a.mu.Unlock()
	a.submitPrompt(ctx, true)
	var roomID string
	waitFor(t, 6*time.Second, "open conversation", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		cv := a.st.Active()
		if cv != nil && cv.Name == "files" {
			roomID = cv.ID
			return true
		}
		return false
	})
	openViaList(t, a, ctx, roomID)

	path := filepath.Join(dir, "测试 文件.txt")
	want := []byte("file contents\n")
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.st.RestoreInput("keep this caption")
	a.handleEvent(ctx, tcell.NewEventPaste(true))
	for _, r := range `"` + path + `"` {
		a.handleEvent(ctx, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	a.handleEvent(ctx, tcell.NewEventPaste(false))
	cv := a.st.Active()
	draft := cv.AttachmentDraft
	token := a.st.Token
	text := a.st.InputText()
	a.mu.Unlock()
	if draft == nil || draft.Path != path || draft.File.Name != filepath.Base(path) ||
		draft.ClientMsgID != "" || text != "keep this caption" {
		t.Fatalf("paste did not stage attachment: %+v, draft text %q", draft, text)
	}
	waitFor(t, 6*time.Second, "daily attachment quota in the composer", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return draft.Quota != nil && strings.Contains(screenText(scr), "Daily quota 10.0 MiB · 10.0 MiB remaining")
	})
	tr := a.tr.Load()
	var msg protocol.Message
	a.handleComposerKey(ctx, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModCtrl))
	waitFor(t, 6*time.Second, "attachment delivery", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, m := range cv.Messages {
			if m.Attachment != nil && cv.AttachmentDraft == nil {
				msg = m
				return true
			}
		}
		return false
	})
	if msg.Body != text || msg.Attachment.Name != filepath.Base(path) || msg.Attachment.Size != int64(len(want)) {
		t.Fatalf("message does not preserve caption or attachment: %+v", msg)
	}
	dest := filepath.Join(dir, "saved.txt")
	if err := receiveAttachment(ctx, tr, token, msg, dest, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("saved %q, error %v", got, err)
	}
}
