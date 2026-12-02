package app

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/views"
)

func (a *App) attachmentsReady() bool {
	tr := a.tr.Load()
	return a.st.State == client.StateReady && a.st.Token != "" && tr != nil && tr.SupportsAttachments()
}

func (a *App) attachmentVIPLimits() bool {
	tr := a.tr.Load()
	return tr != nil && tr.UsesAttachmentVIPLimits()
}

func (a *App) detectAttachmentPaste(data string) bool {
	if !a.attachmentsReady() || a.st.Active() == nil {
		return false
	}
	path := strings.TrimSpace(data)
	if len(path) >= 2 && ((path[0] == '"' && path[len(path)-1] == '"') ||
		(path[0] == '\'' && path[len(path)-1] == '\'')) {
		path = path[1 : len(path)-1]
	}
	if strings.ContainsAny(path, "\x00\r\n\t\"") || !filepath.IsAbs(path) ||
		strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	a.stageAttachment(a.st.Active(), path, info)
	return true
}

func (a *App) stageAttachment(cv *client.Conversation, path string, info os.FileInfo) {
	name := filepath.Base(path)
	switch {
	case cv.AttachmentDraft != nil:
		a.setStatus(i18n.AttachmentOne.Get(a.lang), true)
	case !info.Mode().IsRegular() || !protocol.ValidAttachmentName(name):
		a.setStatus(i18n.AttachmentBadFile.Get(a.lang), true)
	case info.Size() > protocol.MaxAttachmentBytes:
		a.setStatus(i18n.AttachmentTooLarge.Get(a.lang), true)
	case info.Size() > protocol.StandardAttachmentBytes && a.attachmentVIPLimits() && !a.vipActive():
		a.setStatus(i18n.AttachmentVIPRequired.Get(a.lang), true)
	default:
		cv.AttachmentDraft = &client.AttachmentDraft{
			Path: path, File: protocol.Attachment{Name: name, Size: info.Size()},
		}
		a.refreshAttachmentQuota(cv)
	}
}

// The server is authoritative. Refresh while the draft is visible so uploads
// in another session, VIP changes and the daily reset appear without reposting.
func (a *App) refreshAttachmentQuota(cv *client.Conversation) {
	draft, tr := cv.AttachmentDraft, a.tr.Load()
	now := nowTime()
	if draft == nil || draft.QuotaLoading || now.Before(draft.NextQuotaCheck) ||
		a.st.State != client.StateReady || tr == nil || !tr.SupportsAttachmentDailyQuota() {
		return
	}
	draft.QuotaLoading = true
	draft.NextQuotaCheck = now.Add(15 * time.Second)
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		status, err := tr.GetAttachmentQuota(ctx)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.st.Conversations[cv.ID] != cv || cv.AttachmentDraft != draft {
			return
		}
		draft.QuotaLoading = false
		if a.tr.Load() != tr {
			draft.NextQuotaCheck = time.Time{}
			return
		}
		if err == nil {
			draft.Quota = &status
		} else {
			draft.Quota = nil
		}
		a.markDirty()
	}()
}

func attachmentFailure(lang i18n.Lang, err error, fallback i18n.T) string {
	var serverErr *protocol.Error
	if errors.As(err, &serverErr) {
		switch serverErr.Code {
		case protocol.CodeAttachmentTooLarge:
			return i18n.AttachmentTooLarge.Get(lang)
		case protocol.CodeVIPRequired:
			return i18n.AttachmentVIPRequired.Get(lang)
		case protocol.CodeAttachmentQuota:
			return i18n.AttachmentQuota.Get(lang)
		case protocol.CodeAttachmentDailyQuota:
			return i18n.AttachmentDailyQuota.Get(lang)
		case protocol.CodeAttachmentExpired:
			return i18n.AttachmentExpired.Get(lang)
		default:
			return i18n.ErrText(serverErr.Code, "").Get(lang)
		}
	}
	return fallback.Get(lang)
}

// sendAttachmentLocked leaves the draft in place until the server confirms.
// If the response is lost, the next send reuses the same client message ID.
func (a *App) sendAttachmentLocked(ctx context.Context, tr *client.Transport, cv *client.Conversation, draft *client.AttachmentDraft) {
	if draft.Sending {
		return
	}
	if !a.attachmentsReady() {
		a.setStatus(i18n.AttachmentUploadFailed.Get(a.lang), true)
		return
	}
	if draft.ClientMsgID == "" {
		draft.ClientMsgID = rand.Text()
	}
	draft.Sending = true
	req := protocol.SendMessageReq{ConversationID: cv.ID, Body: a.st.InputText(), ClientMsgID: draft.ClientMsgID}
	uid, token, path, part := a.st.UserID, a.st.Token, draft.Path, draft.File
	go func() {
		msg, err := uploadAttachmentFile(ctx, tr, token, req, path, part)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.st.UserID != uid || a.st.Conversations[cv.ID] != cv {
			return
		}
		draft.Sending = false
		if err != nil {
			a.setStatus(attachmentFailure(a.lang, err, i18n.AttachmentUploadFailed), true)
			draft.NextQuotaCheck = time.Time{}
			a.refreshAttachmentQuota(cv)
		} else {
			a.st.InsertMessage(msg, true)
			cv.AttachmentDraft = nil
			if a.st.ActiveID == cv.ID && a.st.InputText() == req.Body {
				a.st.TakeInput()
			} else if a.st.ActiveID != cv.ID && string(cv.Draft) == req.Body {
				cv.Draft = nil
			}
		}
		a.markDirty()
	}()
}

func uploadAttachmentFile(ctx context.Context, tr *client.Transport, token string, req protocol.SendMessageReq, path string, part protocol.Attachment) (protocol.Message, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return protocol.Message{}, err
	}
	if !stat.Mode().IsRegular() {
		return protocol.Message{}, errors.New("attachment is no longer a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return protocol.Message{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return protocol.Message{}, err
	}
	if !os.SameFile(stat, info) {
		return protocol.Message{}, errors.New("attachment changed while opening")
	}
	if info.Size() > protocol.MaxAttachmentBytes {
		return protocol.Message{}, protocol.NewErrorCode(protocol.CodeAttachmentTooLarge)
	}
	part.Size = info.Size()
	return tr.UploadAttachment(ctx, token, req, part, io.LimitReader(f, part.Size))
}

type attachmentDialogMode int

const (
	attachmentList attachmentDialogMode = iota
	attachmentActions
	attachmentAddPath
	attachmentSavePath
	attachmentNativeAdd
	attachmentNativeSave
)

type attachmentDialog struct {
	mode     attachmentDialogMode
	room     *client.Conversation
	messages []protocol.Message
	selected int
	action   int
	path     []rune
}

type attachmentPickerResult struct {
	dialog *attachmentDialog
	path   string
	err    error
}

func (*attachmentPickerResult) When() time.Time { return time.Now() }

func (a *App) attachmentWheelItems() []wheelItem {
	cv := a.st.Active()
	if !a.attachmentsReady() || cv == nil {
		return nil
	}
	var items []wheelItem
	if !a.st.Muted(nowTime().UnixMilli()) {
		if cv.AttachmentDraft == nil {
			items = append(items, wheelItem{Label: i18n.AttachmentAdd, Run: (*App).openAttachmentPicker})
		} else if !cv.AttachmentDraft.Sending {
			items = append(items, wheelItem{Label: i18n.AttachmentRemove, Run: (*App).removeAttachment})
		}
	}
	for _, msg := range cv.Messages {
		if msg.Attachment != nil && !msg.Deleted && !msg.Attachment.Expired(nowMillis()) {
			items = append(items, wheelItem{Label: i18n.AttachmentBrowse, Run: (*App).openAttachmentList})
			break
		}
	}
	return items
}

func (a *App) openAttachmentPicker(ctx context.Context) {
	if cv := a.st.Active(); cv != nil && a.attachmentsReady() &&
		cv.AttachmentDraft == nil && !a.st.Muted(nowTime().UnixMilli()) {
		d := &attachmentDialog{mode: attachmentAddPath, room: cv}
		a.ui.attachmentDialog, a.ui.Dialog = d, views.DialogAttachment
		if nativeAttachmentPicker {
			d.mode = attachmentNativeAdd
			a.startNativeAttachmentPicker(ctx, d, "", false)
		}
	}
}

func (a *App) removeAttachment(context.Context) {
	if cv := a.st.Active(); cv != nil && cv.AttachmentDraft != nil && !cv.AttachmentDraft.Sending {
		cv.AttachmentDraft = nil
	}
}

func (a *App) openAttachmentList(context.Context) {
	cv := a.st.Active()
	if cv == nil || !a.attachmentsReady() {
		return
	}
	d := &attachmentDialog{mode: attachmentList, room: cv}
	for i := len(cv.Messages) - 1; i >= 0; i-- {
		if msg := cv.Messages[i]; msg.Attachment != nil && !msg.Deleted && !msg.Attachment.Expired(nowMillis()) {
			d.messages = append(d.messages, msg)
		}
	}
	if len(d.messages) != 0 {
		a.ui.attachmentDialog, a.ui.Dialog = d, views.DialogAttachment
	}
}

func (a *App) closeAttachmentDialog() {
	a.ui.attachmentDialog, a.ui.Dialog = nil, views.DialogNone
}

func (a *App) startNativeAttachmentPicker(ctx context.Context, d *attachmentDialog, name string, save bool) {
	go func() {
		path, err := pickAttachmentPath(name, save)
		ev := &attachmentPickerResult{dialog: d, path: path, err: err}
		for ctx.Err() == nil {
			if a.scr.PostEvent(ev) == nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	}()
}

func (a *App) finishAttachmentPicker(ctx context.Context, result *attachmentPickerResult) {
	d := result.dialog
	if a.ui.Dialog != views.DialogAttachment || a.ui.attachmentDialog != d {
		return
	}
	if result.err != nil {
		if d.mode == attachmentNativeAdd {
			d.mode = attachmentAddPath
		} else {
			d.mode = attachmentSavePath
			d.path = []rune(d.messages[d.selected].Attachment.Name)
		}
		return
	}
	switch {
	case result.path == "" && d.mode == attachmentNativeSave:
		d.mode = attachmentActions
	case result.path == "":
		a.closeAttachmentDialog()
	case d.mode == attachmentNativeAdd:
		a.confirmAttachmentPath(ctx, d, result.path, false)
	case d.mode == attachmentNativeSave:
		a.confirmAttachmentPath(ctx, d, result.path, true)
	}
}

func (a *App) handleAttachmentDialogKey(ctx context.Context, ev *tcell.EventKey) {
	d := a.ui.attachmentDialog
	if d == nil {
		a.closeAttachmentDialog()
		return
	}
	if ev.Key() == tcell.KeyCtrlC {
		a.ui.Quitting = true
		return
	}
	if d.mode == attachmentNativeAdd || d.mode == attachmentNativeSave {
		return
	}
	if ev.Key() == tcell.KeyEscape {
		switch d.mode {
		case attachmentActions:
			d.mode = attachmentList
		case attachmentSavePath:
			d.mode = attachmentActions
		default:
			a.closeAttachmentDialog()
		}
		return
	}
	if d.mode == attachmentSavePath || d.mode == attachmentAddPath {
		switch ev.Key() {
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			d.path = d.path[:max(0, len(d.path)-1)]
		case tcell.KeyCtrlU:
			d.path = nil
		case tcell.KeyRune:
			d.path = append(d.path, ev.Rune())
		case tcell.KeyEnter:
			a.confirmAttachmentPath(ctx, d, string(d.path), false)
		}
		return
	}
	selection, count := &d.selected, len(d.messages)
	if d.mode == attachmentActions {
		selection, count = &d.action, len(d.actions(a.lang))
	}
	switch ev.Key() {
	case tcell.KeyUp, tcell.KeyBacktab:
		*selection = max(0, *selection-1)
	case tcell.KeyDown, tcell.KeyTab:
		*selection = min(count-1, *selection+1)
	case tcell.KeyEnter:
		if d.mode == attachmentList {
			d.mode, d.action = attachmentActions, 0
		} else if d.action == 0 {
			name := d.messages[d.selected].Attachment.Name
			if nativeAttachmentPicker {
				d.mode = attachmentNativeSave
				a.startNativeAttachmentPicker(ctx, d, name, true)
			} else {
				d.mode, d.path = attachmentSavePath, []rune(name)
			}
		} else {
			a.fetchAttachment(ctx, d, "", false)
		}
	}
}

func (d *attachmentDialog) actions(lang i18n.Lang) []string {
	rows := []string{i18n.AttachmentSave.Get(lang)}
	if d.messages[d.selected].Attachment.ImageExtension() != "" {
		rows = append(rows, i18n.AttachmentOpenImage.Get(lang))
	}
	return rows
}

func (a *App) attachmentDialogModel() views.AttachmentDialogModel {
	d := a.ui.attachmentDialog
	if d == nil {
		return views.AttachmentDialogModel{}
	}
	m := views.AttachmentDialogModel{Title: i18n.AttachmentBrowse.Get(a.lang), Hint: i18n.AttachmentNav.Get(a.lang)}
	switch d.mode {
	case attachmentList:
		for _, msg := range d.messages {
			m.Rows = append(m.Rows, views.AttachmentLabel(*msg.Attachment))
		}
		m.Selected = d.selected
	case attachmentActions:
		m.Detail = views.AttachmentLabel(*d.messages[d.selected].Attachment)
		m.Rows, m.Selected = d.actions(a.lang), d.action
	case attachmentAddPath, attachmentSavePath:
		m.Title = i18n.AttachmentAdd.Get(a.lang)
		if d.mode == attachmentSavePath {
			m.Title = i18n.AttachmentSave.Get(a.lang)
		}
		m.Rows = []string{string(d.path)}
		m.Hint, m.Editing = i18n.AttachmentPathHint.Get(a.lang), true
	case attachmentNativeAdd, attachmentNativeSave:
		m.Hint = i18n.AttachmentPickerHint.Get(a.lang)
	}
	return m
}

func (a *App) confirmAttachmentPath(ctx context.Context, d *attachmentDialog, path string, overwriteAllowed bool) {
	if a.st.Active() != d.room || !a.attachmentsReady() {
		a.closeAttachmentDialog()
		return
	}
	if path == "" {
		return
	}
	if d.mode == attachmentAddPath || d.mode == attachmentNativeAdd {
		info, err := os.Stat(path)
		if err != nil || a.st.Muted(nowTime().UnixMilli()) {
			a.setStatus(i18n.AttachmentBadFile.Get(a.lang), true)
		} else {
			a.stageAttachment(d.room, path, info)
		}
		a.closeAttachmentDialog()
		return
	}
	if !overwriteAllowed {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			a.closeAttachmentDialog()
			a.setStatus(i18n.AttachmentFileExists.Get(a.lang), true)
			return
		}
	}
	a.fetchAttachment(ctx, d, path, overwriteAllowed)
}

func (a *App) fetchAttachment(ctx context.Context, d *attachmentDialog, dest string, overwriteAllowed bool) {
	a.closeAttachmentDialog()
	if a.st.Active() != d.room || !a.attachmentsReady() {
		return
	}
	tr, token, uid := a.tr.Load(), a.st.Token, a.st.UserID
	msg := d.messages[d.selected]
	if msg.Attachment.Expired(nowMillis()) {
		a.setStatus(i18n.AttachmentExpired.Get(a.lang), true)
		return
	}
	a.setStatus(i18n.AttachmentDownloading.Get(a.lang), false)
	go func() {
		err := receiveAttachment(ctx, tr, token, msg, dest, overwriteAllowed)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.st.UserID != uid || a.tr.Load() != tr {
			return
		}
		switch {
		case err != nil && dest == "":
			a.setStatus(attachmentFailure(a.lang, err, i18n.AttachmentOpenFailed), true)
		case err != nil:
			a.setStatus(attachmentFailure(a.lang, err, i18n.AttachmentDownloadFailed), true)
		case dest != "":
			a.setStatus(i18n.AttachmentSaved.Get(a.lang), false)
		default:
			a.setStatus("", false)
		}
		a.markDirty()
	}()
}

func receiveAttachment(ctx context.Context, tr *client.Transport, token string, msg protocol.Message, dest string, overwriteAllowed bool) error {
	part := msg.Attachment
	dir, pattern := filepath.Dir(dest), ".link-chat-*"
	if dest == "" {
		ext := part.ImageExtension()
		if ext == "" {
			return errors.New("unsupported image format")
		}
		dir, pattern = "", "link-chat-*"+ext
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	tmp := f.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmp)
		}
	}()
	err = tr.DownloadAttachment(ctx, token, msg.ID, part.Size, f)
	if err == nil && dest == "" {
		var magic [512]byte
		n, _ := f.ReadAt(magic[:], 0)
		if http.DetectContentType(magic[:n]) != part.Type {
			err = errors.New("attachment is not the declared image format")
		}
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if dest != "" {
		if overwriteAllowed {
			return os.Rename(tmp, dest)
		}
		return os.Link(tmp, dest)
	}
	if err := openAttachmentImage(tmp); err != nil {
		return err
	}
	keep = true
	time.AfterFunc(30*time.Minute, func() { _ = os.Remove(tmp) })
	return nil
}
