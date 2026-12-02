package app

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/views"
)

type vipCenterState struct {
	Redeem *redeemState
	Scroll int
}

func (a *App) vipCenterModel(focused, nameInFlight bool) views.VIPCenterModel {
	m := views.VIPCenterModel{Status: a.vipLabel(), Focused: focused, NameInFlight: nameInFlight,
		Scroll: a.ui.VIPCenter.Scroll, AttachmentVIPLimits: a.attachmentVIPLimits()}
	if tr := a.tr.Load(); tr != nil {
		m.AttachmentDailyQuota = tr.SupportsAttachmentDailyQuota()
		m.ChannelLifetimes = tr.SupportsChannelLifetimes()
	}
	if form := a.ui.VIPCenter.Redeem; form != nil {
		m.Redeem = &views.VIPRedeemModel{Code: form.code, Message: form.message, Busy: form.busy, Failed: form.failed}
	}
	return m
}

func (a *App) handleVIPCenterKey(ev *tcell.EventKey) {
	switch ev.Key() {
	case tcell.KeyEnter, tcell.KeyRight:
		a.openRedeem()
	case tcell.KeyEscape, tcell.KeyLeft:
		a.moveFocus(client.FocusList)
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
		w, h := a.scr.Size()
		r := views.ContentRect(w, h)
		last := views.VIPCenterScrollLimit(r, a.lang, a.vipCenterModel(true, false))
		step := 1
		switch ev.Key() {
		case tcell.KeyUp:
			step = -1
		case tcell.KeyPgUp:
			step = -max(1, r.H-8)
		case tcell.KeyPgDn:
			step = max(1, r.H-8)
		case tcell.KeyHome:
			step = -last
		case tcell.KeyEnd:
			step = last
		}
		a.ui.VIPCenter.Scroll = clamp(min(a.ui.VIPCenter.Scroll, last)+step, 0, last)
	}
}

type vipState struct {
	supported     bool
	status        protocol.VIPStatus
	received      time.Time
	revision      uint64
	savingSetting string
	caretTrial    caretTrialState
}

type redeemState struct {
	code    string
	message string
	failed  bool
	busy    bool
	ticket  uint64
}

func (a *App) vipRemainingMillis() int64 {
	if !a.vip.supported || !a.vip.status.Active || a.vip.status.ServerTime <= 0 ||
		a.vip.status.ExpiresAt <= a.vip.status.ServerTime {
		return 0
	}
	remaining := a.vip.status.ExpiresAt - a.vip.status.ServerTime
	return max(0, remaining-time.Since(a.vip.received).Milliseconds())
}

func (a *App) vipActive() bool {
	return a.st.State == client.StateReady && a.vipRemainingMillis() > 0
}

func (a *App) vipLocked(key, value string) bool {
	return protocol.SettingRequiresVIP(key, value) && !a.vipActive()
}

func (a *App) resetVIPLocked() {
	a.vip = vipState{}
	a.fallbackVIPSettingsLocked()
}

func (a *App) fallbackVIPSettingsLocked() {
	if protocol.SettingRequiresVIP("self_text", a.cfg.SelfText) {
		a.cfg.SelfText = "default"
	}
	if protocol.SettingRequiresVIP("other_text", a.cfg.OtherText) {
		a.cfg.OtherText = "default"
	}
	if protocol.IsVIPCaretEffect(a.cfg.CaretEffect) {
		a.cfg.CaretEffect = protocol.CaretEffectNone
	}
	if protocol.IsVIPSendEffect(a.cfg.SendEffect) {
		a.cfg.SendEffect = protocol.SendEffectNone
	}
	if protocol.SettingRequiresVIP("theme", a.st.ThemeName) {
		a.cfg.Theme = theme.DefaultName
		a.st.ThemeName = theme.DefaultName
		a.applyTheme()
	} else if protocol.SettingRequiresVIP("theme", a.tokens.Name) {
		a.applyTheme()
	}
}

func (a *App) tickVIPLocked() {
	if !a.vip.status.Active {
		return
	}
	if !a.vipActive() {
		a.vip.status.Active = false
		a.fallbackVIPSettingsLocked()
		a.markDirty()
	}
	if (a.ui.Page == client.PageMe || a.ui.Page == client.PageVIPCenter) && a.st.Focus == client.FocusInput {
		a.markDirty()
	}
}

func (a *App) acceptVIPLocked(status protocol.VIPStatus) bool {
	wasActive := a.vipActive()
	a.vip.status = status
	a.vip.received = time.Now()
	a.vip.revision++
	if !a.vipActive() {
		a.fallbackVIPSettingsLocked()
	}
	a.markDirty()
	changed := a.vipActive() != wasActive
	if changed {
		a.vipSettingsRevision++
	}
	return changed && a.vipActive()
}

func (a *App) refreshVIP(tr *client.Transport) {
	if tr == nil || !tr.SupportsVIP() || !a.lockTransport(tr) {
		return
	}
	revision := a.vip.revision
	a.mu.Unlock()

	frame, err := a.settingsCallOn(tr, protocol.OpVIPGet, nil)
	var status protocol.VIPStatus
	if err != nil || frame.Type != protocol.TypeRes || decodeData(frame, &status) != nil || !a.lockTransport(tr) {
		return
	}
	defer a.mu.Unlock()
	if a.st.State == client.StateReady && revision == a.vip.revision {
		a.acceptVIPLocked(status)
	}
}

func (a *App) onVIPUpdated(tr *client.Transport, data json.RawMessage) {
	var status protocol.VIPStatus
	if json.Unmarshal(data, &status) != nil || !a.lockTransport(tr) {
		return
	}
	changed := a.vip.supported && a.st.State == client.StateReady && status.ServerTime >= a.vip.status.ServerTime && a.acceptVIPLocked(status)
	revision := a.vipSettingsRevision
	a.mu.Unlock()
	if changed {
		go a.restoreVIPSettings(tr, revision)
	}
}

func (a *App) restoreVIPSettings(tr *client.Transport, revision uint64) {
	frame, err := a.settingsCallOn(tr, protocol.OpSettingsGet, nil)
	var result protocol.SettingsGetRes
	if err != nil || frame.Type != protocol.TypeRes || decodeData(frame, &result) != nil || !result.Exists || !a.lockTransport(tr) {
		return
	}
	defer a.mu.Unlock()
	if !a.vipActive() || revision != a.vipSettingsRevision || a.vip.savingSetting != "" {
		return
	}
	settings := a.cfg.accountSettings()
	changed := false
	for key, value := range result.Settings {
		if protocol.SettingRequiresVIP(key, value) && settings[key] != value {
			settings[key] = value
			changed = true
		}
	}
	if changed {
		a.applyOrDefer(settings)
	}
}

func (a *App) saveVIPSetting(key, value string) {
	a.mu.Lock()
	tr := a.tr.Load()
	if tr == nil || a.vipLocked(key, value) || a.vip.savingSetting != "" {
		a.mu.Unlock()
		return
	}
	a.vip.savingSetting = key
	a.mu.Unlock()
	go func() {
		frame, err := a.settingsCallOn(tr, protocol.OpSettingsPut, protocol.SettingsPutReq{
			Settings: protocol.Settings{key: value},
		})
		if !a.lockTransport(tr) {
			return
		}
		a.vip.savingSetting = ""
		if a.st.State != client.StateReady {
			a.mu.Unlock()
			return
		}
		var saved protocol.SettingsRes
		success := err == nil && frame.Type == protocol.TypeRes && decodeData(frame, &saved) == nil
		if success {
			settings := a.cfg.accountSettings()
			settings[key] = saved.Settings[key]
			a.applyAccountSettings(settings)
			a.vipSettingsRevision++
			a.setStatus(i18n.SetSaved.Get(a.lang), false)
		} else if err == nil && errorCode(frame) == protocol.CodeVIPRequired {
			a.acceptVIPLocked(protocol.VIPStatus{})
			a.setStatus(i18n.VIPRequired.Get(a.lang), true)
		} else {
			a.setStatus(i18n.SettingsNotSynced.Get(a.lang), true)
		}
		a.mu.Unlock()
		if !success {
			a.refreshVIP(tr)
			a.syncSettingsOn(tr)
		}
	}()
}

func (a *App) vipLabel() string {
	if a.st.State != client.StateReady {
		return i18n.VIPOffline.Get(a.lang)
	}
	if !a.vip.supported {
		return i18n.VIPUnsupported.Get(a.lang)
	}
	if !a.vipActive() {
		if a.vip.status.ServerTime == 0 {
			return i18n.VIPChecking.Get(a.lang)
		}
		return i18n.VIPInactive.Get(a.lang)
	}
	ms := a.vipRemainingMillis()
	seconds := ms / 1000
	if ms%1000 != 0 {
		seconds++
	}
	var remaining string
	if seconds >= 86400 {
		remaining = fmt.Sprintf(i18n.VIPRemainingDays.Get(a.lang), seconds/86400, seconds%86400/3600)
	} else {
		remaining = fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds%3600/60, seconds%60)
	}
	return "VIP · " + remaining + " · " + time.UnixMilli(a.vip.status.ExpiresAt).Format("2006-01-02 15:04:05")
}

func (a *App) openRedeem() {
	if a.page() != client.PageVIPCenter || a.st.Focus != client.FocusInput {
		a.showEntryPage(client.EntryVIP)
	}
	if a.st.State != client.StateReady || !a.vip.supported {
		a.setStatus(a.vipLabel(), true)
		return
	}
	a.ui.VIPCenter.Redeem = &redeemState{}
}

func (a *App) handleRedeemKey(ev *tcell.EventKey) {
	a.mu.Lock()
	defer a.mu.Unlock()
	form := a.ui.VIPCenter.Redeem
	if form == nil {
		return
	}
	if ev.Key() == tcell.KeyEscape {
		a.ui.VIPCenter.Redeem = nil
		return
	}
	if form.busy {
		return
	}
	switch ev.Key() {
	case tcell.KeyRune:
		r := ev.Rune()
		if len(form.code) < 32 && (r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			form.code += string(r)
			a.setInlineNotice(&form.message, "")
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(form.code) > 0 {
			form.code = form.code[:len(form.code)-1]
			a.setInlineNotice(&form.message, "")
		}
	case tcell.KeyCtrlU:
		form.code = ""
		a.setInlineNotice(&form.message, "")
	case tcell.KeyEnter:
		if len(form.code) != 32 {
			form.failed = true
			a.setInlineNotice(&form.message, i18n.VIPCodeInvalid.Get(a.lang))
			return
		}
		tr := a.tr.Load()
		if tr == nil || a.st.State != client.StateReady || !a.vip.supported {
			form.failed = true
			a.setInlineNotice(&form.message, a.vipLabel())
			return
		}
		form.busy = true
		form.ticket++
		go a.redeemVIP(tr, form, form.ticket, form.code, a.vip.revision)
	}
}

func (a *App) redeemVIP(tr *client.Transport, form *redeemState, ticket uint64, code string, revision uint64) {
	frame, err := a.settingsCallOn(tr, protocol.OpVIPRedeem, protocol.VIPRedeemReq{Code: code})
	if !a.lockTransport(tr) {
		return
	}
	var result protocol.VIPRedeemRes
	success := err == nil && frame.Type == protocol.TypeRes && decodeData(frame, &result) == nil
	changed := success && a.st.State == client.StateReady && revision == a.vip.revision && a.acceptVIPLocked(result.VIP)
	if a.ui.VIPCenter.Redeem == form && form.ticket == ticket {
		form.busy, form.failed = false, !success
		if success {
			form.code = ""
			expires := time.UnixMilli(result.GrantedExpiresAt).Format("2006-01-02 15:04:05")
			switch {
			case result.GrantedExpiresAt <= result.VIP.ServerTime:
				form.failed = true
				a.setInlineNotice(&form.message, fmt.Sprintf(i18n.VIPRedeemAlreadyExpired.Get(a.lang), expires))
			case result.AlreadyRedeemed || !result.VIP.Active:
				form.failed = true
				a.setInlineNotice(&form.message, i18n.VIPRedeemAlreadyUsed.Get(a.lang))
			default:
				form.message = fmt.Sprintf(i18n.VIPRedeemSuccess.Get(a.lang), vipDurationLabel(result.Seconds, a.lang), expires)
			}
		} else {
			a.setInlineNotice(&form.message, vipRedeemError(frame, a.lang))
		}
		a.markDirty()
	}
	vipSettingsRevision := a.vipSettingsRevision
	a.mu.Unlock()
	if changed {
		a.restoreVIPSettings(tr, vipSettingsRevision)
	}
}

func vipDurationLabel(seconds int64, lang i18n.Lang) string {
	switch {
	case seconds%86400 == 0:
		return fmt.Sprintf(i18n.VIPDurationDays.Get(lang), seconds/86400)
	case seconds%3600 == 0:
		return fmt.Sprintf(i18n.VIPDurationHours.Get(lang), seconds/3600)
	default:
		return fmt.Sprintf(i18n.VIPDurationMinutes.Get(lang), seconds/60)
	}
}

func vipRedeemError(frame protocol.Frame, lang i18n.Lang) string {
	switch errorCode(frame) {
	case protocol.CodeBenefitCodeInvalid:
		return i18n.VIPCodeInvalid.Get(lang)
	case protocol.CodeBenefitCodeExpired:
		return i18n.VIPCodeExpired.Get(lang)
	case protocol.CodeBenefitCodeRevoked:
		return i18n.VIPCodeRevoked.Get(lang)
	case protocol.CodeBenefitCodeUsed:
		return i18n.VIPCodeUsed.Get(lang)
	case protocol.CodeRateLimited:
		return i18n.VIPCodeRateLimited.Get(lang)
	case protocol.CodeUnauthorized:
		return i18n.VIPOffline.Get(lang)
	default:
		return i18n.VIPCodeRetry.Get(lang)
	}
}
