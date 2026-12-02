package app

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
)

func (a *App) sendCurrent(ctx context.Context) {
	a.sendDraft(ctx, false)
}

func (a *App) sendDraft(ctx context.Context, retry bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	tr, cv := a.tr.Load(), a.st.Active()
	if a.st.State != client.StateReady || tr == nil || cv == nil || a.st.Muted(nowTime().UnixMilli()) {
		return
	}
	if draft := cv.AttachmentDraft; draft != nil && (!retry || draft.ClientMsgID != "") {
		a.sendAttachmentLocked(ctx, tr, cv, draft)
		return
	}

	text := a.st.InputText()
	req := protocol.SendMessageReq{ConversationID: cv.ID, Body: text}
	clearDraft := true
	if len(cv.FailedSends) > 0 {
		failed := cv.FailedSends[0]
		restored := failed.Restored && text == failed.Request.Body
		if retry || restored {
			req = failed.Request
			cv.FailedSends = cv.FailedSends[1:]
			clearDraft = restored
			retry = false
		}
	}
	if retry || strings.TrimSpace(req.Body) == "" {
		return
	}
	if req.ClientMsgID == "" {
		req.ClientMsgID = rand.Text()
	}
	if clearDraft {
		a.rememberSendFlight(req, cv)
		a.st.TakeInput()
	}
	a.st.InputErr = ""
	uid := a.st.UserID
	go func() {
		f, err := tr.Call(ctx, protocol.OpMessageSend, req, 20*time.Second)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.st.UserID != uid || a.st.Conversations[req.ConversationID] != cv {
			delete(a.anim.pendingSends, req.ClientMsgID)
			return
		}

		var result protocol.MessageEvent
		if err == nil && f.Type == protocol.TypeRes && decodeData(f, &result) == nil && result.Message.ID != "" {
			isNew := a.st.InsertMessage(result.Message, true)
			a.confirmSendFlight(result.Message, isNew)
			delete(a.anim.pendingSends, req.ClientMsgID)
		} else {
			delete(a.anim.pendingSends, req.ClientMsgID)
			code := ""
			if err == nil && f.Type == protocol.TypeError {
				code = errorCode(f)
			}
			a.recordFailedSend(cv, req, code)
			if code == protocol.CodeMuted && a.tr.Load() == tr {
				var info protocol.SanctionInfo
				_ = decodeData(f, &info)
				a.applyMuteLocked(info)
			}
		}
		a.markDirty()
	}()
}

// recordFailedSend keeps every failed message available for retry. It puts the
// first failure back into an empty draft so the user can see and edit it.
func (a *App) recordFailedSend(cv *client.Conversation, req protocol.SendMessageReq, code string) {
	failed := client.FailedSend{Request: req, Code: code, NoticeUntil: nowTime().Add(statusLife)}
	if len(cv.FailedSends) == 0 {
		if a.st.ActiveID == cv.ID {
			if len(a.st.Input) == 0 {
				a.st.RestoreInput(req.Body)
				failed.Restored = true
			}
		} else if len(cv.Draft) == 0 {
			cv.Draft = []rune(req.Body)
			failed.Restored = true
		}
	}
	cv.FailedSends = append(cv.FailedSends, failed)
}

func (a *App) composerError() string {
	if a.st.InputErr != "" {
		return a.st.InputErr
	}
	cv := a.st.Active()
	if cv == nil || len(cv.FailedSends) == 0 {
		return ""
	}
	failure := cv.FailedSends[len(cv.FailedSends)-1]
	if !nowTime().Before(failure.NoticeUntil) {
		return ""
	}
	message := i18n.SendFailed.Get(a.lang)
	if code := failure.Code; code != "" {
		message = i18n.ErrText(code, "").Get(a.lang)
	}
	return message + " · " + i18n.RetryHint.Get(a.lang)
}
