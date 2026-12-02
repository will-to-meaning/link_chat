package views

import (
	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/i18n"
	"link-chat/pkg/tui/layout"
	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/widget"
)

type VIPRedeemModel struct {
	Code, Message string
	Busy, Failed  bool
}

type VIPCenterModel struct {
	Status                string
	Focused, NameInFlight bool
	AttachmentVIPLimits   bool
	AttachmentDailyQuota  bool
	ChannelLifetimes      bool
	Scroll                int
	Redeem                *VIPRedeemModel
}

type VIPCenter struct {
	T theme.Tokens
}

const vipCenterBodyTop = 7

func vipCenterWidth(r widget.Rect) int {
	return max(1, min(r.W-4, 72))
}

type vipCenterLine struct {
	text    string
	heading bool
}

func vipCenterLines(r widget.Rect, lang i18n.Lang, m VIPCenterModel) []vipCenterLine {
	var lines []vipCenterLine
	section := func(title i18n.T, paragraphs ...i18n.T) {
		lines = append(lines, vipCenterLine{text: title.Get(lang), heading: true})
		for _, p := range paragraphs {
			for _, line := range layout.Wrap(p.Get(lang), vipCenterWidth(r)) {
				lines = append(lines, vipCenterLine{text: line})
			}
		}
	}
	perks := []i18n.T{i18n.VIPThemePerk, i18n.VIPMessageColorPerk, i18n.VIPCaretEffectPerk}
	if m.AttachmentVIPLimits {
		perks = append(perks, i18n.VIPAttachmentPerk)
	}
	if m.AttachmentDailyQuota {
		perks = append(perks, i18n.VIPAttachmentDailyPerk)
	}
	section(i18n.VIPCurrentPerks, perks...)
	lines = append(lines, vipCenterLine{})
	channelTitle := i18n.VIPPlannedChannels
	if m.ChannelLifetimes {
		channelTitle = i18n.VIPChannelPerks
	}
	section(channelTitle, i18n.VIPChannelStandard, i18n.VIPChannelMember,
		i18n.VIPChannelTemporary, i18n.VIPChannelDowngrade, i18n.VIPChannelRestore)
	return lines
}

func VIPCenterScrollLimit(r widget.Rect, lang i18n.Lang, m VIPCenterModel) int {
	return max(0, len(vipCenterLines(r, lang, m))-max(1, r.H-vipCenterBodyTop-1))
}

func (v VIPCenter) Render(s tcell.Screen, r widget.Rect, m VIPCenterModel, lang i18n.Lang) {
	if r.Empty() {
		return
	}
	c := widget.NewCanvas(s, v.T, r)
	c.Fill(v.T.Base())
	pageTitle(c, v.T, r, i18n.VIPCenter.Get(lang), m.Focused, m.NameInFlight)
	centre := func(y int, text string, st tcell.Style) {
		text = layout.Truncate(text, max(0, r.W-2))
		c.Text((r.W-layout.StringWidth(text))/2, y, text, st)
	}
	centre(2, m.Status, v.T.Muted())
	if m.Redeem != nil {
		v.renderRedeem(c, r, m.Redeem, lang, centre)
		return
	}

	width := vipCenterWidth(r)
	x := (r.W - width) / 2
	button := " " + i18n.VIPRedeemPerks.Get(lang) + " "
	buttonWidth := min(width, layout.StringWidth(button))
	style := v.T.SurfaceStyle()
	if m.Focused {
		style = v.T.Selected()
	}
	c.TextFill((r.W-buttonWidth)/2, 4, buttonWidth, layout.Truncate(button, buttonWidth), style)

	lines := vipCenterLines(r, lang, m)
	shown := max(0, r.H-vipCenterBodyTop-1)
	start := min(m.Scroll, max(0, len(lines)-shown))
	for i, line := range lines[start:min(start+shown, len(lines))] {
		style := v.T.Body()
		if line.heading {
			style = v.T.Heading()
		}
		c.Text(x, vipCenterBodyTop+i, line.text, style)
	}
	if m.Focused {
		centre(r.H-1, i18n.VIPCenterKeys.Get(lang), v.T.Faint())
	}
}

func (v VIPCenter) renderRedeem(c *widget.Canvas, r widget.Rect, form *VIPRedeemModel, lang i18n.Lang, centre func(int, string, tcell.Style)) {
	width := min(vipCenterWidth(r), 48)
	centre(4, i18n.VIPRedeem.Get(lang), v.T.Heading())
	Dialog{T: v.T}.fieldRow(c, (r.W-width)/2, 6, width, form.Code, !form.Busy)
	y := 8
	for _, line := range layout.Wrap(i18n.VIPRedeemHint.Get(lang), vipCenterWidth(r)) {
		centre(y, line, v.T.Muted())
		y++
	}
	message, style := form.Message, v.T.SuccessStyle()
	if form.Failed {
		style = v.T.DangerStyle()
	}
	if form.Busy {
		message, style = i18n.VIPRedeeming.Get(lang), v.T.Muted()
	}
	for i, line := range layout.Wrap(message, vipCenterWidth(r)) {
		centre(y+1+i, line, style)
	}
}
