package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
	"link-chat/pkg/tui/views"
)

func TestVIPClientRedeemsAndLocksAtExpiry(t *testing.T) {
	hs, st := startServerWithStorage(t, nil)
	a, ctx := runApp(t, "ws"+strings.TrimPrefix(hs.URL, "http")+"/ws", Config{}, "vip.json")
	registerAndWait(t, a, ctx, "tryvip")
	waitFor(t, 10*time.Second, "the initial settings upload", func() bool {
		a.mu.Lock()
		uid := a.st.UserID
		a.mu.Unlock()
		_, exists, err := st.UserSettings(uid)
		return err == nil && exists
	})
	codes, err := st.CreateBenefitCodes(60, 0, 1, storage.AuditEntry{ActorID: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.ui.Page = client.PageMe
	a.openRedeem()
	if a.ui.VIPCenter.Redeem == nil {
		a.mu.Unlock()
		t.Fatal("server did not advertise VIP support")
	}
	a.mu.Unlock()
	for _, r := range codes[0].Code {
		a.handleRedeemKey(tcell.NewEventKey(tcell.KeyRune, r, 0))
	}
	a.handleRedeemKey(specialKey(tcell.KeyEnter))
	waitFor(t, 10*time.Second, "VIP redemption", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		form := a.ui.VIPCenter.Redeem
		return a.vipActive() && form != nil && !form.busy && !form.failed && form.message != "" && form.code == ""
	})
	a.handleRedeemKey(specialKey(tcell.KeyEscape))
	a.saveVIPSetting("theme", "starlight")
	waitSettings(t, a, "the saved Starlight theme", func(c Config) bool { return c.Theme == "starlight" })
	a.saveVIPSetting("self_text", "orange")
	waitSettings(t, a, "the saved VIP text color", func(c Config) bool { return c.SelfText == "orange" })
	a.commitSettingChoice(views.SetCaretEffect, "ripple")
	waitSettings(t, a, "the saved VIP caret effect", func(c Config) bool { return c.CaretEffect == "ripple" })
	a.mu.Lock()
	a.vip.received = time.Now().Add(-61 * time.Second)
	a.tickVIPLocked()
	fellBack := !a.vipActive() && a.tokens.Name == "ink" && a.currentValue(views.SetTheme) == "ink" &&
		a.transcriptLayout().SelfText == "" && a.effectiveCaretEffect(nowTime()) == protocol.CaretEffectNone
	uid := a.st.UserID
	a.mu.Unlock()
	if !fellBack {
		t.Fatal("client did not fall back at expiry")
	}

	publish := func(requestID string, seconds int64, revoke bool) {
		t.Helper()
		if _, err := st.ChangeVIP(uid, requestID, seconds, revoke, storage.AuditEntry{ActorID: "operator"}); err != nil {
			t.Fatal(err)
		}
		status, err := st.VIP(uid)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		a.onTransportEvent(a.tr.Load(), protocol.EvVIPUpdated, payload)
	}
	publish("renew-after-expiry", 60, false)
	waitSettings(t, a, "VIP settings restored on renewal", func(c Config) bool {
		return c.Theme == "starlight" && c.SelfText == "orange" && c.CaretEffect == "ripple"
	})
	publish("revoke", 0, true)
	waitSettings(t, a, "Ink restored on revoked VIP", func(c Config) bool { return c.Theme == "ink" })
}

func TestVIPClientLocksCachedThemeWithoutCapability(t *testing.T) {
	f := &fakeSettings{}
	a := syncApp(t, f)
	a.st.State = client.StateReady
	a.cfg.Theme = "starlight"
	a.cfg.SelfText, a.cfg.OtherText = "orange", "white"
	if got := a.vipLabel(); got != i18n.VIPUnsupported.Get(a.lang) {
		t.Fatalf("old server status %q", got)
	}
	a.openRedeem()
	if a.ui.VIPCenter.Redeem != nil {
		t.Fatal("opened redemption on an older server")
	}
	a.previewSetting("theme", "starlight")
	if a.tokens.Name != "ink" {
		t.Fatalf("locked preview used %s", a.tokens.Name)
	}
	labels := a.choiceLabels(views.SetTheme)
	starIndex := -1
	for i, value := range a.choiceValues(views.SetTheme) {
		if value == "starlight" {
			starIndex = i
			break
		}
	}
	if starIndex < 0 || !strings.Contains(labels[starIndex], i18n.VIPOpen.Get(a.lang)) {
		t.Fatalf("the gated choice was not labelled: %v", labels)
	}
	a.commitSettingChoice(views.SetTheme, "starlight")
	a.commitSettingChoice(views.SetSelfText, "orange")
	if a.messageLayout().SelfText != "" || a.messageLayout().OtherText != "white" {
		t.Fatal("a cached VIP text color became active or white was locked")
	}
	a.syncSettingsAfterSignIn()
	if f.putCount() != 1 || f.puts[0]["theme"] != "" || f.puts[0]["self_text"] != "" ||
		f.puts[0]["other_text"] != "white" || f.puts[0]["language"] == "" {
		t.Fatalf("first patch should skip the gated cache and upload free settings: %v", f.puts)
	}
	a.applyAccountSettings(protocol.Settings{"theme": "starlight"})
	if a.tokens.Name != "ink" || a.cfg.Theme != "ink" {
		t.Fatalf("a cached VIP preference enabled Starlight")
	}
}

func TestStarlightCanBePreviewedWithoutVIP(t *testing.T) {
	a, _ := newKeyTestApp(t)
	now := freezeClock(t, time.Unix(5000, 0))
	a.openSettings()
	a.settleFold()
	for cat, category := range views.Categories() {
		for item, setting := range category.Items {
			if setting.ID == views.SetTheme {
				a.ui.SettingsNav = views.SettingsNav{Cat: cat, Item: item, Level: views.LevelChoose}
			}
		}
	}
	for i, value := range a.choiceValues(views.SetTheme) {
		if value == "starlight" {
			a.ui.SettingsNav.Choice = i
		}
	}
	a.openChoiceFan()
	*now = now.Add(time.Second)
	_, preview, _ := a.previewLayout()
	a.render()
	drawn := a.ui.SettingsDrawn.Preview
	_, _, style, _ := a.scr.GetContent(drawn.X, drawn.Y)
	_, bg, _ := style.Decompose()
	if drawn.Empty() || preview.Name != "starlight" || bg != preview.Bg || a.tokens.Name == "starlight" || a.cfg.Theme == "starlight" {
		t.Fatal("the selected Starlight palette should appear only in the settings preview")
	}
	a.ui.Wheel = wheelState{
		Open: true, Items: []wheelItem{setting(views.SetTheme, i18n.SetTheme)},
	}
	a.openSub(views.SetTheme)
	a.ui.Wheel.Sub.Sel = a.ui.SettingsNav.Choice
	a.render()
	_, _, style, _ = a.scr.GetContent(0, 0)
	_, bg, _ = style.Decompose()
	if bg != preview.Bg || a.tokens.Name == "starlight" || a.cfg.Theme == "starlight" {
		t.Fatal("the wheel should render the candidate for one frame without applying it")
	}
	a.commitSettingChoice(views.SetTheme, "starlight")
	if a.cfg.Theme == "starlight" || !a.st.StatusErr {
		t.Fatal("previewing Starlight must not unlock saving it")
	}
}

func TestVIPRequiredNoticeExpires(t *testing.T) {
	a, _ := newKeyTestApp(t)
	now := freezeClock(t, time.Unix(5000, 0))
	a.commitSettingChoice(views.SetTheme, "starlight")
	if !a.st.StatusErr || a.st.StatusMsg != i18n.VIPRequired.Get(a.lang) {
		t.Fatal("expected the VIP requirement as an error notice")
	}
	a.expireStatus(now.Add(statusLife - time.Millisecond))
	if a.st.StatusMsg == "" {
		t.Fatal("the VIP notice disappeared early")
	}
	a.expireStatus(now.Add(statusLife + time.Millisecond))
	if a.st.StatusErr || a.st.StatusMsg != "" {
		t.Fatal("the VIP notice stayed after its timeout")
	}
}

func TestVIPClientReportsRepeatRedemption(t *testing.T) {
	now := time.Date(2026, time.November, 30, 11, 34, 0, 0, time.Local)
	expiredAt := now.Add(-7 * time.Second)
	current := protocol.VIPStatus{Active: true, ExpiresAt: now.Add(time.Hour).UnixMilli(), ServerTime: now.UnixMilli()}
	for _, tc := range []struct {
		name     string
		expires  time.Time
		status   protocol.VIPStatus
		repeated bool
		want     string
	}{
		{"fresh", now.Add(time.Minute), current, false, "Redeemed 1 min of VIP."},
		{"active repeat", now.Add(time.Minute), current, true, "You already redeemed this code."},
		{"ended while another grant is active", expiredAt, current, true, "The original VIP grant expired at 2026-11-30 11:33:53."},
		{"ended on older server", expiredAt, protocol.VIPStatus{ServerTime: now.UnixMilli()}, false, "The original VIP grant expired at 2026-11-30 11:33:53."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newKeyTestApp(t)
			a.lang = i18n.EN
			form := &redeemState{busy: true, code: "example"}
			a.ui.VIPCenter.Redeem = form
			a.settingsCallFn = func(op string, data any) (protocol.Frame, error) {
				return protocol.NewRes("r", protocol.VIPRedeemRes{
					RewardType: storage.RewardVIPDuration, Seconds: 60, GrantedExpiresAt: tc.expires.UnixMilli(),
					AlreadyRedeemed: tc.repeated, VIP: tc.status,
				})
			}
			a.redeemVIP(nil, form, 0, form.code, 0)
			wantFailed := tc.repeated || !tc.expires.After(now)
			if form.busy || form.failed != wantFailed || form.code != "" || !strings.Contains(form.message, tc.want) {
				t.Fatalf("redemption form %+v, want message containing %q and failed=%t", form, tc.want, wantFailed)
			}
		})
	}
}

func TestVIPCenterNavigation(t *testing.T) {
	a, ctx := newSidebarApp(t)
	a.lang = i18n.EN
	a.st.MotionOff = true
	a.vip.supported = true
	a.ui.Selected = client.IndexOfNew(a.st.SidebarRows(), client.SectionDM)
	a.handleKey(ctx, specialKey(tcell.KeyUp))
	if a.page() != client.PageVIPCenter {
		t.Fatalf("sidebar selection opened %v, want VIP Center", a.page())
	}
	a.handleKey(ctx, specialKey(tcell.KeyRight))
	a.render()
	screen := screenText(a.scr.(tcell.SimulationScreen))
	for _, want := range []string{"VIP Center", "Redeem your vip perks", "VIP themes", "Channel perks (planned)"} {
		if !strings.Contains(screen, want) {
			t.Errorf("VIP Center is missing %q", want)
		}
	}
	a.scr.(tcell.SimulationScreen).SetSize(48, 16)
	a.handleKey(ctx, specialKey(tcell.KeyEnd))
	if a.ui.VIPCenter.Scroll == 0 {
		t.Fatal("the channel rules cannot be scrolled on a compact terminal")
	}
	a.handleKey(ctx, specialKey(tcell.KeyEnter))
	if a.ui.VIPCenter.Redeem == nil {
		t.Fatal("Enter did not open redemption from VIP Center")
	}
	a.handleKey(ctx, specialKey(tcell.KeyEscape))
	if a.page() != client.PageVIPCenter || a.ui.VIPCenter.Redeem != nil {
		t.Fatal("Escape did not take redemption back to VIP Center")
	}
	a.handleKey(ctx, specialKey(tcell.KeyEscape))
	a.scr.(tcell.SimulationScreen).SetSize(100, 30)
	a.handleKey(ctx, specialKey(tcell.KeyF1))
	for i, item := range a.ui.Wheel.Items {
		if item.Label == i18n.VIPRedeemPerks {
			a.ui.Wheel.Sel = i
			a.handleKey(ctx, specialKey(tcell.KeyEnter))
			if a.page() != client.PageVIPCenter || a.ui.VIPCenter.Redeem == nil {
				t.Fatal("the sidebar shortcut did not open redemption directly")
			}
			return
		}
	}
	t.Fatal("the sidebar wheel is missing the direct redemption shortcut")
}
