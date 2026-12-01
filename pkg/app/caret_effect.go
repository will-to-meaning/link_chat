package app

import (
	"fmt"
	"time"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/views"
)

type caretTrialState struct {
	supported     bool
	sendSupported bool
	busy          bool
	status        protocol.CaretTrialStatus
	until         time.Time
	reset         time.Time
}

func caretEffectLabel(effect string) i18n.T {
	if label, ok := i18n.CaretEffectNames[effect]; ok {
		return label
	}
	return i18n.CaretNone
}

func (a *App) effectiveCaretEffect(now time.Time) string {
	return a.effectiveChatEffect(now, protocol.CaretEffectKey, a.cfg.CaretEffect, a.vip.caretTrial.supported)
}

func (a *App) effectiveSendEffect(now time.Time) string {
	return a.effectiveChatEffect(now, protocol.SendEffectKey, a.cfg.SendEffect, a.vip.caretTrial.sendSupported)
}

func (a *App) effectiveChatEffect(now time.Time, key, saved string, supported bool) string {
	trial := &a.vip.caretTrial
	if a.st.State == client.StateReady && supported {
		if a.vipActive() {
			if protocol.SettingRequiresVIP(key, saved) {
				return saved
			}
		} else if now.Before(trial.until) && protocol.SettingRequiresVIP(key, trial.status.Effect) {
			return trial.status.Effect
		}
	}
	return protocol.CaretEffectNone
}

func sendEffectLabel(effect string) i18n.T {
	switch effect {
	case protocol.SendScatter:
		return i18n.SendEffectScatter
	case protocol.SendArc:
		return i18n.SendEffectArc
	case protocol.SendTeleport:
		return i18n.SendEffectTeleport
	}
	return i18n.SendEffectOriginal
}

func (a *App) supportsEffect(id views.SettingID) bool {
	if id == views.SetSendEffect {
		return a.vip.caretTrial.sendSupported
	}
	return a.vip.caretTrial.supported
}

func (a *App) effectSettingText(id views.SettingID) string {
	now := nowTime()
	name := a.currentValue(id)
	label := a.valueLabel(id, name)
	if a.st.State != client.StateReady || !a.supportsEffect(id) || a.vipActive() {
		return label
	}
	if name != protocol.CaretEffectNone {
		seconds := int((a.vip.caretTrial.until.Sub(now) + time.Second - 1) / time.Second)
		return fmt.Sprintf(i18n.CaretTrialRemaining.Get(a.lang), label, seconds/60, seconds%60)
	}
	if now.Before(a.vip.caretTrial.reset) {
		return label + " · " + i18n.CaretTrialUsedLabel.Get(a.lang)
	}
	return label + " · " + i18n.CaretTrialOffer.Get(a.lang)
}

func (a *App) acceptCaretTrial(status protocol.CaretTrialStatus) {
	trial := &a.vip.caretTrial
	if (!trial.supported && !trial.sendSupported) || status.Revision < trial.status.Revision ||
		status.Revision == trial.status.Revision && status.ServerTime < trial.status.ServerTime {
		return
	}
	now := nowTime()
	remaining := max(0, status.ExpiresAt-status.ServerTime)
	until := now.Add(time.Duration(remaining) * time.Millisecond)
	if status.Revision == trial.status.Revision && !trial.until.IsZero() && trial.until.Before(until) {
		until = trial.until
	}
	trial.status, trial.until = status, until
	trial.reset = now.Add(time.Duration(max(0, status.ResetAt-status.ServerTime)) * time.Millisecond)
	a.markDirty()
}

func (a *App) refreshCaretTrial(tr *client.Transport) {
	if tr != nil && (tr.SupportsCaretEffects() || tr.SupportsSendEffects()) {
		a.requestCaretTrial(tr, "")
	}
}

// commitEffectTrialChoice handles trial choices. VIP selections use the normal
// account settings save path.
func (a *App) commitEffectTrialChoice(id views.SettingID, effect string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	tr := a.tr.Load()
	if a.st.State != client.StateReady || tr == nil {
		a.setStatus(i18n.CaretEffectOffline.Get(a.lang), true)
		return true
	}
	if !a.supportsEffect(id) {
		a.setStatus(i18n.CaretEffectOldServer.Get(a.lang), true)
		return true
	}
	if a.vip.supported && a.vip.status.ServerTime == 0 {
		a.setStatus(i18n.VIPChecking.Get(a.lang), false)
		go a.refreshVIP(tr)
		return true
	}
	if a.vipActive() {
		return false
	}
	if a.vip.caretTrial.busy {
		a.setStatus(i18n.VIPSettingSaving.Get(a.lang), false)
		return true
	}
	a.vip.caretTrial.busy = true
	go a.requestCaretTrial(tr, effect)
	return true
}

func (a *App) requestCaretTrial(tr *client.Transport, effect string) {
	frame, err := a.settingsCallOn(tr, protocol.OpCaretTrial, protocol.CaretTrialRequest{Effect: effect})
	var status protocol.CaretTrialStatus
	ok := err == nil && frame.Type == protocol.TypeRes && decodeData(frame, &status) == nil
	if !a.lockTransport(tr) {
		return
	}
	defer a.mu.Unlock()
	if a.st.State != client.StateReady || (!a.vip.caretTrial.supported && !a.vip.caretTrial.sendSupported) {
		return
	}
	if effect != "" {
		a.vip.caretTrial.busy = false
	}
	if !ok {
		if effect != "" {
			a.setStatus(i18n.CaretTrialFailed.Get(a.lang), true)
			a.markDirty()
		}
		return
	}
	a.acceptCaretTrial(status)
	if effect == "" {
		return
	}
	active := protocol.CaretEffectNone
	if nowTime().Before(a.vip.caretTrial.until) {
		active = a.vip.caretTrial.status.Effect
	}
	label := func(name string) string {
		if protocol.IsVIPSendEffect(name) {
			return sendEffectLabel(name).Get(a.lang)
		}
		return caretEffectLabel(name).Get(a.lang)
	}
	switch {
	case effect == protocol.CaretEffectNone:
		a.setStatus(i18n.CaretTrialEnded.Get(a.lang), false)
	case active == effect:
		a.setStatus(fmt.Sprintf(i18n.CaretTrialStarted.Get(a.lang), label(effect)), false)
	case active != protocol.CaretEffectNone:
		a.setStatus(fmt.Sprintf(i18n.CaretTrialAnother.Get(a.lang), label(active)), true)
	default:
		a.setStatus(i18n.CaretTrialUsed.Get(a.lang), true)
	}
}

func (a *App) noteCaretTyping() {
	now := nowTime()
	gap := now.Sub(a.anim.lastCaretKey)
	a.anim.caretStrength = max(.36, min(1, 1.10-gap.Seconds()/.75))
	a.anim.lastCaretKey = now
}

func (a *App) caretEffectPreview(now time.Time) views.CaretEffectModel {
	name := a.effectiveCaretEffect(now)
	elapsed := now.Sub(a.anim.shimmerStart)
	if item, ok := a.currentItem(); ok && item.ID == views.SetCaretEffect && a.choosing() {
		choices := a.choiceValues(item.ID)
		if choice := a.ui.SettingsNav.Choice; choice >= 0 && choice < len(choices) {
			name, elapsed = choices[choice], now.Sub(a.ui.ChoiceFan.previewStart)
		}
	}
	return views.CaretEffectModel{Name: name, Elapsed: elapsed, Seed: 1, Preview: true}
}
