package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func TestVIPConcurrentProtocolRedemption(t *testing.T) {
	hs, s := testServerWith(t, func(cfg *Config) {
		cfg.TrustProxy = true
		cfg.TrustedProxyCIDRs = []string{"127.0.0.1/32"}
	}, io.Discard)
	codes, err := s.st.CreateBenefitCodes(900, 0, 1, storage.AuditEntry{ActorID: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	request := protocol.VIPRedeemReq{Code: codes[0].Code}
	clients := []*client{
		dial(t, hs),
		dial(t, hs),
		dialWithHeaders(t, hs, http.Header{"X-Forwarded-For": {"198.51.100.8"}}),
	}
	users := make([]string, len(clients))
	for i, c := range clients {
		users[i] = c.register(fmt.Sprintf("claimant%d", i), pw).User.ID
	}
	anonymous := dial(t, hs)
	anonymous.hello()
	anonymous.callErr(protocol.OpVIPRedeem, request, protocol.CodeUnauthorized)

	start := make(chan struct{})
	results := make(chan struct {
		index int
		frame protocol.Frame
	}, len(clients))
	for i, c := range clients {
		go func() {
			<-start
			results <- struct {
				index int
				frame protocol.Frame
			}{i, c.call(protocol.OpVIPRedeem, request)}
		}()
	}
	close(start)
	winner := -1
	var original protocol.VIPRedeemRes
	for range clients {
		got := <-results
		var payload protocol.ResPayload
		if err := json.Unmarshal(got.frame.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if got.frame.Type == protocol.TypeRes {
			if winner >= 0 || json.Unmarshal(payload.Data, &original) != nil || original.Seconds != 900 || original.AlreadyRedeemed {
				t.Fatalf("unexpected successful redemption: %s", got.frame.Payload)
			}
			winner = got.index
		} else if payload.Code != protocol.CodeBenefitCodeUsed {
			t.Fatalf("unexpected redemption error: %s", got.frame.Payload)
		}
	}
	if winner == -1 {
		t.Fatal("no redemption succeeded")
	}
	before, err := s.st.BenefitCodes(0, 5)
	if err != nil || len(before) != 1 || before[0].UsedBy != users[winner] || before[0].UsedAt == 0 {
		t.Fatalf("usage details %+v: %v", before, err)
	}
	from, to := before[0].UsedAt, before[0].UsedAt+1
	if count, err := s.st.CountBenefitDetails(nil, from, to); err != nil || count != 1 {
		t.Fatalf("preview clear count %d: %v", count, err)
	}
	if count, err := s.st.ClearBenefitDetails(nil, from, to, storage.AuditEntry{ActorID: "operator"}); err != nil || count != 1 {
		t.Fatalf("clear count %d: %v", count, err)
	}
	var retry protocol.VIPRedeemRes
	clients[winner].callOK(protocol.OpVIPRedeem, request, &retry)
	if !retry.AlreadyRedeemed || retry.GrantedExpiresAt != original.GrantedExpiresAt || !retry.VIP.Active || retry.VIP.ExpiresAt != original.GrantedExpiresAt {
		t.Fatalf("retry %+v, original %+v", retry, original)
	}
	for i, c := range clients {
		if i == winner {
			continue
		}
		c.callErr(protocol.OpVIPRedeem, request, protocol.CodeBenefitCodeUsed)
		var status protocol.VIPStatus
		c.callOK(protocol.OpVIPGet, nil, &status)
		if status.Active || status.ExpiresAt != 0 {
			t.Fatalf("another account received VIP: %+v", status)
		}
		for _, frame := range c.drainEvents() {
			var event protocol.EventPayload
			if json.Unmarshal(frame.Payload, &event) == nil && event.Name == protocol.EvVIPUpdated {
				t.Fatalf("another account received VIP event: %s", frame.Payload)
			}
		}
	}
	after, err := s.st.BenefitCodes(0, 5)
	if err != nil || len(after) != 1 || !after[0].Used || after[0].UsedBy != "" || after[0].UsedAt != 0 {
		t.Fatalf("details restored after retry: %+v: %v", after, err)
	}
}

func TestVIPAdminAndSettingsAuthorization(t *testing.T) {
	hs, s, root, rootID := adminFixture(t)
	otherID := makeUser(t, hs, "viewer")
	if err := s.st.SetUserPerms(otherID, []string{PermStatsView}); err != nil {
		t.Fatal(err)
	}
	viewer := newAdminClient(t, hs)
	if status, _ := viewer.login("viewer"); status != http.StatusOK {
		t.Fatalf("viewer login: %d", status)
	}
	c := dial(t, hs)
	uid := c.register("member", pw).User.ID
	path := "/admin/api/accounts/" + uid + "/vip"
	grant := map[string]any{"amount": 2, "unit": "hours", "request_id": "request-1"}
	if status, _ := viewer.post(path, grant); status != http.StatusForbidden {
		t.Fatalf("viewer grant: %d", status)
	}
	if status, _ := viewer.get("/admin/api/benefit-codes"); status != http.StatusForbidden {
		t.Fatalf("viewer lists codes: %d", status)
	}
	c.callOK(protocol.OpSettingsPut, protocol.SettingsPutReq{Settings: protocol.Settings{"language": "zh"}}, nil)
	settings := protocol.SettingsPutReq{Settings: protocol.Settings{"theme": "starlight", "language": "en"}}
	c.callErr(protocol.OpSettingsPut, settings, protocol.CodeVIPRequired)
	for _, name := range []string{"tech", "rain"} {
		c.callErr(protocol.OpSettingsPut, protocol.SettingsPutReq{Settings: protocol.Settings{"theme": name}}, protocol.CodeVIPRequired)
	}
	var current protocol.SettingsGetRes
	c.callOK(protocol.OpSettingsGet, nil, &current)
	if current.Settings["theme"] != "ink" || current.Settings["language"] != "zh" {
		t.Fatalf("denied batch wrote settings: %+v", current)
	}
	c.callOK(protocol.OpSettingsPut, protocol.SettingsPutReq{Settings: protocol.Settings{
		"self_text": "white", "other_text": "red", "self_border": "violet",
	}}, nil)
	c.callErr(protocol.OpSettingsPut, protocol.SettingsPutReq{Settings: protocol.Settings{
		"self_text": "orange", "other_text": "blue",
	}}, protocol.CodeVIPRequired)
	c.callOK(protocol.OpSettingsGet, nil, &current)
	if current.Settings["theme"] != "ink" || current.Settings["self_text"] != "white" ||
		current.Settings["other_text"] != "red" || current.Settings["self_border"] != "violet" {
		t.Fatalf("free palette or atomic color settings failed: %+v", current)
	}
	for range 2 {
		if status, body := root.post(path, grant); status != http.StatusOK {
			t.Fatalf("root grant: %d %v", status, body)
		}
	}
	entries, err := s.st.ListAudit(storage.AuditFilter{ActorID: rootID, Action: "vip_grant"})
	if err != nil || len(entries) != 1 || entries[0].Target != uid || entries[0].Detail["before"] != "0" || entries[0].Detail["after"] == "0" {
		t.Fatalf("grant audit %+v: %v", entries, err)
	}
	var saved protocol.SettingsRes
	for _, name := range []string{"tech", "rain"} {
		c.callOK(protocol.OpSettingsPut, protocol.SettingsPutReq{Settings: protocol.Settings{"theme": name}}, &saved)
		if saved.Settings["theme"] != name {
			t.Fatalf("VIP could not save %s: %+v", name, saved.Settings)
		}
	}
	settings.Settings["self_text"], settings.Settings["other_text"] = "orange", "violet"
	c.callOK(protocol.OpSettingsPut, settings, &saved)
	if saved.Settings["theme"] != "starlight" || saved.Settings["self_text"] != "orange" || saved.Settings["other_text"] != "violet" {
		t.Fatalf("VIP settings did not apply: %+v", saved)
	}
	if status, body := root.post(path, map[string]any{"revoke": true}); status != http.StatusOK {
		t.Fatalf("root revoke: %d %v", status, body)
	}
	foundRevoke := false
	for _, frame := range c.drainEvents() {
		var event protocol.EventPayload
		var vip protocol.VIPStatus
		if json.Unmarshal(frame.Payload, &event) == nil && event.Name == protocol.EvVIPUpdated &&
			json.Unmarshal(event.Data, &vip) == nil && !vip.Active && vip.ExpiresAt == 0 {
			foundRevoke = true
		}
	}
	if !foundRevoke {
		t.Fatal("connection did not receive VIP revocation")
	}
	c.callOK(protocol.OpSettingsGet, nil, &current)
	if current.Settings["theme"] != "ink" || current.Settings["language"] != "en" ||
		current.Settings["self_text"] != "default" || current.Settings["other_text"] != "default" {
		t.Fatalf("settings after revocation: %+v", current)
	}
	if status, _ := root.post(path, map[string]any{"amount": 1, "unit": "days"}); status != http.StatusOK {
		t.Fatalf("root regrant: %d", status)
	}
	c.callOK(protocol.OpSettingsGet, nil, &current)
	if current.Settings["theme"] != "starlight" || current.Settings["self_text"] != "orange" || current.Settings["other_text"] != "violet" {
		t.Fatalf("VIP preferences were lost: %+v", current)
	}

	status, creation := root.post("/admin/api/benefit-codes", map[string]any{"amount": 20, "unit": "minutes", "count": 2})
	if status != http.StatusCreated {
		t.Fatalf("create codes: %d %v", status, creation)
	}
	codes := creation["codes"].([]any)
	first := codes[0].(map[string]any)
	second := codes[1].(map[string]any)
	if first["code"] == second["code"] || first["seconds"] != float64(1200) {
		t.Fatalf("unexpected batch generation")
	}
	c.callOK(protocol.OpVIPRedeem, protocol.VIPRedeemReq{Code: first["code"].(string)}, nil)
	filter := map[string]any{"ids": []string{first["id"].(string)}}
	if status, _ := root.post("/admin/api/benefit-codes/clear-details", filter); status != http.StatusBadRequest {
		t.Fatalf("unconfirmed clear: %d", status)
	}
	filter["confirm"] = true
	if status, body := root.post("/admin/api/benefit-codes/clear-details", filter); status != http.StatusOK || body["count"] != float64(1) {
		t.Fatalf("confirmed clear: %d %v", status, body)
	}
	if status, _ := root.post("/admin/api/benefit-codes/"+second["id"].(string)+"/revoke", nil); status != http.StatusOK {
		t.Fatalf("revoke unused code: %d", status)
	}
	for _, path := range []string{"/admin/api/benefit-codes", "/admin/api/audit"} {
		status, body := root.get(path)
		if status != http.StatusOK {
			t.Fatalf("GET %s: %d", path, status)
		}
		blob, _ := json.Marshal(body)
		for _, row := range []map[string]any{first, second} {
			if strings.Contains(string(blob), row["code"].(string)) || strings.Contains(string(blob), "digest") {
				t.Fatalf("GET %s disclosed a secret", path)
			}
		}
	}
}

func TestVIPRedemptionLimitsAccountAndSource(t *testing.T) {
	hs, s := testServer(t)
	s.redeemAccount = newRateLimiter(1, time.Minute, 0, 0)
	s.redeemSource = newRateLimiter(2, time.Minute, 0, 0)
	a, b, c := dial(t, hs), dial(t, hs), dial(t, hs)
	a.register("first", pw)
	b.register("second", pw)
	c.register("third", pw)
	for _, actor := range []*client{a, b} {
		actor.callErr(protocol.OpVIPRedeem, protocol.VIPRedeemReq{Code: "invalid"}, protocol.CodeBenefitCodeInvalid)
		actor.callErr(protocol.OpVIPRedeem, protocol.VIPRedeemReq{Code: "invalid"}, protocol.CodeRateLimited)
	}
	c.callErr(protocol.OpVIPRedeem, protocol.VIPRedeemReq{Code: "invalid"}, protocol.CodeRateLimited)
}
