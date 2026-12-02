package app

import (
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/tui/views"
)

const composeTipDuration = 6 * time.Second

const (
	composeCtrlEnterSend = "ctrl_enter_send"
	composeEnterSend     = "enter_send"
)

func (c Config) composeKeyMode() string {
	if c.ComposeKeys == composeEnterSend {
		return composeEnterSend
	}
	return composeCtrlEnterSend
}

func (a *App) composeKeysHint() string {
	if a.cfg.composeKeyMode() == composeEnterSend {
		return i18n.ComposeEnterSends.Get(a.lang)
	}
	return i18n.ComposeCtrlEnterSends.Get(a.lang)
}

func (a *App) composeKeysTip(now time.Time) string {
	if a.page() != client.PageConversation || a.st.Focus != client.FocusInput || a.st.ActiveID == "" {
		a.ui.composeTipRoom = ""
		return ""
	}
	if a.ui.composeTipRoom != a.st.ActiveID {
		a.ui.composeTipRoom = a.st.ActiveID
		a.ui.composeTipUntil = now.Add(composeTipDuration)
	}
	if !now.Before(a.ui.composeTipUntil) || a.st.State != client.StateReady || a.st.Muted(now.UnixMilli()) {
		return ""
	}
	return a.composeKeysHint()
}

func (a *App) setComposeKeyMode(mode string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.cfg
	cfg.ComposeKeys = mode
	if err := SaveConfig(a.cfgPath, cfg); err != nil {
		a.setStatus(i18n.ComposeKeysSaveFailed.Get(a.lang), true)
		return
	}
	a.cfg.ComposeKeys = mode
	if a.page() == client.PageConversation && a.st.Focus == client.FocusInput {
		a.ui.composeTipUntil = nowTime().Add(composeTipDuration)
	}
	a.setStatus(i18n.SetSaved.Get(a.lang), false)
}

func (a *App) pasteComposerKey(ev *tcell.EventKey) {
	if a.ui.Dialog != views.DialogNone || a.page() != client.PageConversation || a.st.Focus != client.FocusInput ||
		a.st.Muted(nowTime().UnixMilli()) {
		return
	}
	cr := a.ui.composePasteCR
	a.ui.composePasteCR = ev.Key() == tcell.KeyEnter
	switch ev.Key() {
	case tcell.KeyEnter:
		a.ui.composePaste = append(a.ui.composePaste, '\n')
	case tcell.KeyCtrlJ:
		if !cr {
			a.ui.composePaste = append(a.ui.composePaste, '\n')
		}
	case tcell.KeyRune:
		a.ui.composePaste = append(a.ui.composePaste, ev.Rune())
	case tcell.KeyTab:
		a.ui.composePaste = append(a.ui.composePaste, '\t')
	}
}

func (a *App) composerPasteEvent(start bool) {
	if start {
		a.ui.composePasting = a.ui.Dialog == views.DialogNone && !a.ui.Wheel.Open &&
			a.page() == client.PageConversation && a.st.Focus == client.FocusInput
		a.ui.composePasteCR = false
		a.ui.composePaste = nil
		a.ui.composePasteRoom = a.st.ActiveID
		return
	}
	pasting, data := a.ui.composePasting, a.ui.composePaste
	a.ui.composePasting, a.ui.composePaste = false, nil
	if !pasting || len(data) == 0 || a.st.ActiveID != a.ui.composePasteRoom ||
		a.ui.Dialog != views.DialogNone || a.page() != client.PageConversation ||
		a.st.Focus != client.FocusInput || a.st.Muted(nowTime().UnixMilli()) {
		return
	}
	if a.detectAttachmentPaste(string(data)) {
		return
	}
	a.st.InsertRunes(data)
	a.noteCaretTyping()
}
