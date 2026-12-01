package app

import (
	"context"
	"testing"
	"time"

	"link-chat/pkg/client"
	"link-chat/pkg/protocol"
)

func TestErrorNoticesExpireAndARepeatedFormErrorRestartsItsTimer(t *testing.T) {
	a, now := stageApp(t)
	a.st.State = client.StateDisconnected
	a.st.RetryIn = 5 * time.Second
	a.setStatus("Server shutting down", true)
	a.connStatus = true
	a.ui.Login.Username = ""
	a.submitLogin(context.Background())
	initial := *now
	if a.ui.Login.Err == "" {
		t.Fatal("expected a login validation message")
	}
	*now = initial.Add(2 * time.Second)
	a.submitLogin(context.Background())
	a.expireStatus(initial.Add(statusLife))
	if a.st.StatusMsg != "" || a.st.StatusErr || a.connStatus || a.st.RetryIn == 0 {
		t.Fatal("connection error did not clear independently of the reconnect countdown")
	}
	if a.ui.Login.Err == "" {
		t.Fatal("repeating the form error should restart its timer")
	}
	a.expireStatus(now.Add(statusLife))
	if a.ui.Login.Err != "" {
		t.Fatal("form error remained after its renewed timer")
	}
}

func TestFailedSendNoticeExpiresWithoutLosingRetry(t *testing.T) {
	a, _ := newOpenKeyTestApp(t)
	now := freezeClock(t, time.Unix(6000, 0))
	cv := a.st.Active()
	req := protocol.SendMessageReq{ConversationID: cv.ID, Body: "kept draft", ClientMsgID: "failed"}
	a.recordFailedSend(cv, req, protocol.CodeMessageTooLong)
	if a.composerError() == "" {
		t.Fatal("send failure should be visible before it expires")
	}
	*now = now.Add(statusLife)
	if a.composerError() != "" || a.st.InputText() != req.Body ||
		len(cv.FailedSends) != 1 || cv.FailedSends[0].Request != req {
		t.Fatal("expiring the message should retain the draft and retry")
	}
}
