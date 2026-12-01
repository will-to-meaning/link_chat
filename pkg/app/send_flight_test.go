package app

import (
	"testing"
	"time"

	"link-chat/pkg/protocol"
)

func TestSendFlightWaitsForAConfirmedMessageAndRunsOnce(t *testing.T) {
	a, _ := newOpenKeyTestApp(t)
	now := freezeClock(t, time.Unix(5000, 0))
	a.settleFold()
	a.st.UserID = "me"
	room := a.st.Active()
	a.st.RestoreInput("第一行\n第二行")
	req := protocol.SendMessageReq{ConversationID: room.ID, ClientMsgID: "local-send", Body: a.st.InputText()}
	a.rememberSendFlight(req, room)
	if a.anim.pendingSends[req.ClientMsgID] != nil {
		t.Fatal("default sends should display immediately")
	}
	a.vip.caretTrial.sendSupported = true
	a.acceptCaretTrial(protocol.CaretTrialStatus{
		Effect: protocol.SendScatter, ExpiresAt: now.Add(5 * time.Minute).UnixMilli(), ServerTime: now.UnixMilli(),
	})
	a.rememberSendFlight(req, room)
	if a.anim.sent != nil || a.anim.pendingSends[req.ClientMsgID] == nil {
		t.Fatal("send should remember the composer while it waits for confirmation")
	}
	a.st.TakeInput()
	msg := protocol.Message{ID: "saved", ClientMsgID: req.ClientMsgID, ConversationID: room.ID, AuthorID: "me", Body: req.Body}
	a.confirmSendFlight(msg, a.st.InsertMessage(msg, true))
	started := a.anim.sent
	if started == nil || !a.sendFlightMoving(*now) {
		t.Fatal("confirmation did not start the send animation")
	}
	if delay, ok := a.frameDelay(*now); !ok || delay != 16*time.Millisecond {
		t.Fatalf("expected extra flight frames, delay=%v", delay)
	}
	*now = now.Add(200 * time.Millisecond)
	a.confirmSendFlight(msg, a.st.InsertMessage(msg, true))
	if a.anim.sent != started || started.started.Equal(*now) {
		t.Fatal("the duplicate message restarted the animation")
	}
	a.st.MotionOff = true
	if a.sendFlightMoving(*now) {
		t.Fatal("the animation should respect the motion switch")
	}
}
