package app

import (
	"strings"
	"testing"
	"time"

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
	a.commitSettingChoice(views.SetCaretEffect, "wave")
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
}
