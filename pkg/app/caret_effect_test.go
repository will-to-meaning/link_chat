package app

import (
	"strings"
	"testing"
	"time"

	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/views"
)

func TestCaretTrialClientUsesServerDeadlineAndNeverSavesTrialAsPreference(t *testing.T) {
	hs := startServer(t)
	a, ctx := runApp(t, "ws"+strings.TrimPrefix(hs.URL, "http")+"/ws", Config{}, "caret.json")
	registerAndWait(t, a, ctx, "caretclient")
	waitFor(t, 5*time.Second, "the trial availability", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.vip.caretTrial.status.Available && a.vip.status.ServerTime > 0
	})
	if labels := a.choiceLabels(views.SetCaretEffect); len(labels) != 10 {
		t.Fatalf("expected disabled and nine VIP choices: %v", labels)
	}
	a.commitSettingChoice(views.SetCaretEffect, "voice")
	waitFor(t, 5*time.Second, "the voice trial", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.effectiveCaretEffect(nowTime()) == "voice" && !a.vip.caretTrial.busy
	})
	a.mu.Lock()
	until := a.vip.caretTrial.until
	serverExpiry := a.vip.caretTrial.status.ExpiresAt
	before, at := a.effectiveCaretEffect(until.Add(-time.Millisecond)), a.effectiveCaretEffect(until)
	saved := a.cfg.accountSettings()[protocol.CaretEffectKey]
	a.mu.Unlock()
	if before != "voice" || at != protocol.CaretEffectNone || saved != protocol.CaretEffectNone {
		t.Fatalf("a trial must expire at its deadline and leave preferences alone: %q %q %q", before, at, saved)
	}
	a.commitSettingChoice(views.SetSendEffect, protocol.SendArc)
	waitFor(t, 5*time.Second, "the second style being refused", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return !a.vip.caretTrial.busy && a.st.StatusErr &&
			a.effectiveCaretEffect(nowTime()) == "voice" && !a.vip.caretTrial.until.After(until) &&
			a.vip.caretTrial.status.ExpiresAt == serverExpiry
	})
	a.commitSettingChoice(views.SetCaretEffect, protocol.CaretEffectNone)
	waitFor(t, 5*time.Second, "the stopped trial", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return !a.vip.caretTrial.busy && a.effectiveCaretEffect(nowTime()) == protocol.CaretEffectNone
	})
	a.commitSettingChoice(views.SetSendEffect, protocol.SendArc)
	waitFor(t, 5*time.Second, "the used-trial notice", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.st.StatusErr && a.st.StatusMsg == i18n.CaretTrialUsed.Get(a.lang)
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.statusUntil.IsZero() {
		t.Fatal("the used-trial notice was pinned in the status bar")
	}
	a.expireStatus(a.statusUntil.Add(time.Millisecond))
	if a.st.StatusMsg != "" || a.st.StatusErr {
		t.Fatal("the used-trial notice did not clear when it expired")
	}
}

func TestSendEffectCanUseTheDailyTrial(t *testing.T) {
	hs := startServer(t)
	a, ctx := runApp(t, "ws"+strings.TrimPrefix(hs.URL, "http")+"/ws", Config{}, "send-effect.json")
	registerAndWait(t, a, ctx, "sendeffect")
	waitFor(t, 5*time.Second, "send effect eligibility", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.vip.caretTrial.sendSupported && a.vip.status.ServerTime > 0
	})
	a.commitSettingChoice(views.SetSendEffect, protocol.SendTeleport)
	waitFor(t, 5*time.Second, "the teleport trial", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		now := nowTime()
		return a.effectiveSendEffect(now) == protocol.SendTeleport && !a.vip.caretTrial.busy
	})
	a.mu.Lock()
	expires := a.vip.caretTrial.until
	plain := a.effectiveSendEffect(expires)
	caret := a.effectiveCaretEffect(nowTime())
	permanent := a.cfg.accountSettings()[protocol.SendEffectKey]
	a.mu.Unlock()
	if plain != protocol.SendEffectNone || permanent != protocol.SendEffectNone || caret != protocol.CaretEffectNone {
		t.Fatalf("trial affected other settings or kept the effect after expiry: %q %q %q", plain, permanent, caret)
	}
}
