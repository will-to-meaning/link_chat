package server

import (
	"encoding/json"
	"io"
	"testing"
	"time"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func TestCaretTrialIsAccountWideAndDoesNotUnlockPermanentSetting(t *testing.T) {
	hs, server := testServerWith(t, nil, io.Discard)
	first := dial(t, hs)
	user := first.register("caret_tester", pw).User
	patch := protocol.SettingsPutReq{Settings: protocol.Settings{
		protocol.CaretEffectKey: "ripple", protocol.SendEffectKey: protocol.SendArc,
	}}
	first.callErr(protocol.OpSettingsPut, patch, protocol.CodeVIPRequired)
	first.callErr(protocol.OpCaretTrial, protocol.CaretTrialRequest{Effect: "bad"}, protocol.CodeInvalidArgument)

	first.send(mustFrame(protocol.NewReq("trial-a", protocol.OpCaretTrial, protocol.CaretTrialRequest{Effect: "ripple"})))
	first.send(mustFrame(protocol.NewReq("trial-b", protocol.OpCaretTrial, protocol.CaretTrialRequest{Effect: protocol.SendTeleport})))
	results := map[string]protocol.CaretTrialStatus{}
	for len(results) < 2 {
		frame := first.recv()
		if frame.ID != "trial-a" && frame.ID != "trial-b" {
			continue
		}
		var payload protocol.ResPayload
		var status protocol.CaretTrialStatus
		if frame.Type != protocol.TypeRes || json.Unmarshal(frame.Payload, &payload) != nil || json.Unmarshal(payload.Data, &status) != nil {
			t.Fatalf("invalid trial reply: %s", frame.Payload)
		}
		results[frame.ID] = status
	}
	a, b := results["trial-a"], results["trial-b"]
	if a.Effect == "" || a.Effect != b.Effect || a.ExpiresAt != b.ExpiresAt || a.Revision != 1 || b.Revision != 1 ||
		a.Available || b.Available || max(a.ExpiresAt-a.ServerTime, b.ExpiresAt-b.ServerTime) != (5*time.Minute).Milliseconds() {
		t.Fatalf("competing requests did not agree on a single trial: %+v %+v", a, b)
	}
	second := dial(t, hs)
	second.hello()
	second.callOK(protocol.OpAuthLogin, protocol.LoginReq{Username: user.Username, Password: pw, Device: "desktop"}, nil)
	var after protocol.CaretTrialStatus
	second.callOK(protocol.OpCaretTrial, protocol.CaretTrialRequest{}, &after)
	if after.Effect != a.Effect || after.ExpiresAt != a.ExpiresAt {
		t.Fatalf("another session could not resume the agreed trial: %+v", after)
	}
	second.callErr(protocol.OpSettingsPut, patch, protocol.CodeVIPRequired)
	if _, err := server.st.ChangeVIP(user.ID, "caret-test-grant", 60, false, storage.AuditEntry{ActorID: "operator"}); err != nil {
		t.Fatal(err)
	}
	var saved protocol.SettingsRes
	second.callOK(protocol.OpSettingsPut, patch, &saved)
	if saved.Settings[protocol.CaretEffectKey] != "ripple" || saved.Settings[protocol.SendEffectKey] != protocol.SendArc {
		t.Fatalf("VIP selection did not persist: %+v", saved.Settings)
	}
}
