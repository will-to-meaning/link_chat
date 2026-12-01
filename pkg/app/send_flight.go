package app

import (
	"time"

	"link-chat/pkg/client"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/layout"
	"link-chat/pkg/tui/views"
	"link-chat/pkg/tui/widget"
)

type sendFlight struct {
	origins map[int]views.LetterOrigin
	room    *client.Conversation
	main    widget.Rect
	pressed time.Time
	message protocol.Message
	started time.Time
	style   string
}

func (a *App) sendFlightVisible() bool {
	return a.animated() && a.st.State == client.StateReady && a.page() == client.PageConversation &&
		a.st.Focus == client.FocusInput && a.ui.Scroll == 0 && !a.st.PendingNewMessage &&
		a.ui.Dialog == views.DialogNone && !a.ui.Wheel.Open
}

func (a *App) rememberSendFlight(req protocol.SendMessageReq, room *client.Conversation) {
	now := nowTime()
	style := a.effectiveSendEffect(now)
	if !protocol.IsVIPSendEffect(style) || !a.sendFlightVisible() || a.folding(now) {
		return
	}
	w, h := a.scr.Size()
	main := views.ContentRect(w, h)
	if main.W >= layout.MinViewWidth {
		main = views.MainRectAt(main, a.foldNow(now))
	}
	_, comp := views.ComposerRect(main, wrappedLineCount(req.Body, main.W-6))
	origins := views.ComposerFlightOrigins(comp, a.st.Input, a.st.InputCursor)
	if len(origins) == 0 {
		return
	}
	if a.anim.pendingSends == nil {
		a.anim.pendingSends = make(map[string]*sendFlight)
	}
	a.anim.pendingSends[req.ClientMsgID] = &sendFlight{
		origins: origins, room: room, main: main, pressed: now, style: style,
	}
}

// Both the acknowledgement and the broadcast can arrive first. Consuming the
// local origin here lets either play the same animation at most once.
func (a *App) confirmSendFlight(msg protocol.Message, isNew bool) {
	f := a.anim.pendingSends[msg.ClientMsgID]
	if f == nil || f.room.ID != msg.ConversationID || a.st.UserID != msg.AuthorID {
		return
	}
	delete(a.anim.pendingSends, msg.ClientMsgID)
	now := nowTime()
	if !isNew || !a.sendFlightVisible() || a.st.Active() != f.room || now.Sub(f.pressed) > time.Second ||
		a.effectiveSendEffect(now) != f.style {
		return
	}
	if old := a.anim.sent; old != nil && old.room == f.room && old.message.Seq >= msg.Seq {
		return
	}
	f.message, f.started = msg, now
	a.anim.sent = f
}

func (a *App) sendFlightMoving(now time.Time) bool {
	f := a.anim.sent
	return f != nil && a.st.Active() == f.room && a.sendFlightVisible() &&
		a.effectiveSendEffect(now) == f.style &&
		now.Sub(f.started) < views.MessageFlightDuration(f.style, len(f.origins))
}

func (a *App) messageFlight(main widget.Rect, now time.Time) *views.MessageFlight {
	if a.anim.sent == nil {
		return nil
	}
	if !a.sendFlightMoving(now) || a.anim.sent.main != main {
		a.anim.sent = nil
		return nil
	}
	f := a.anim.sent
	return &views.MessageFlight{ID: f.message.ID, Style: f.style, Age: now.Sub(f.started), Origins: f.origins}
}

func (a *App) sendEffectPreview(now time.Time) *views.SendEffectPreview {
	if !a.choosingSendEffect() {
		return nil
	}
	choices := a.choiceValues(views.SetSendEffect)
	return &views.SendEffectPreview{Style: choices[a.ui.SettingsNav.Choice], Elapsed: now.Sub(a.ui.ChoiceFan.previewStart)}
}

func (a *App) choosingSendEffect() bool {
	item, ok := a.currentItem()
	choice := a.ui.SettingsNav.Choice
	return ok && item.ID == views.SetSendEffect && a.choosing() &&
		choice > 0 && choice < len(a.choiceValues(views.SetSendEffect))
}
