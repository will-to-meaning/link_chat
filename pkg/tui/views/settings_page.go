package views

import (
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/layout"
	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/widget"
)

// SettingsPage draws the settings page on the right-hand side.
type SettingsPage struct {
	T theme.Tokens
}

// SettingsPageModel is what the settings page needs.
type SettingsPageModel struct {
	Nav SettingsNav
	// Focused is true while the page has the keyboard. Without it the page is
	// shown as a preview of itself: no selection highlight, no wheel.
	Focused bool
	// Value is the text of a setting's current value.
	Value func(SettingID) string
	// Choices are the labels of a choice item's values, in order.
	Choices func(SettingID) []string
	// Preview is the chat layout and tokens the preview is drawn with: in the
	// choice mode they carry the candidate, so the preview shows it before it is
	// saved (spec tui-settings / 微型预览).
	Preview      Layout
	PreviewT     theme.Tokens
	PreviewLang  i18n.Lang
	NameInFlight bool
	CaretPreview CaretEffectModel
	CaretMotion  bool
	SendPreview  *SendEffectPreview
	// Drawn, when set, receives where the item under the cursor and the preview
	// ended up, for the candidate fan drawn over the page.
	Drawn *SettingsDrawn
}

// SettingsDrawn is where the settings page drew what the candidate fan needs.
type SettingsDrawn struct {
	// Item is the row of the item under the cursor; Value where its value starts.
	Item  widget.Rect
	Value widget.Rect
	// Preview is the chat preview, zero if none was drawn.
	Preview widget.Rect
}

// Settings page geometry.
const (
	settingsCatW   = 16 // the category column, including its marker
	settingsGap    = 3  // between the columns, with a rule in the middle
	settingsLabelW = 20 // an item's label column
	previewMinW    = 34
	previewMinH    = 4
	previewMaxH    = 16
)

// SettingsTitleX is where the page's title starts in r: centred, like a
// conversation's, so it lands at the same place when the list folds.
func SettingsTitleX(r widget.Rect, lang i18n.Lang) int {
	return r.X + maxInt(0, (r.W-layout.StringWidth(i18n.SettingsTitle.Get(lang)))/2)
}

// Render draws the page.
func (v SettingsPage) Render(s tcell.Screen, r widget.Rect, m SettingsPageModel, lang i18n.Lang) {
	if r.Empty() {
		return
	}
	c := widget.NewCanvas(s, v.T, r)
	c.Fill(v.T.Base())

	// Title, centred.
	title := i18n.SettingsTitle.Get(lang)
	titleStyle := v.T.Faint()
	if m.Focused {
		titleStyle = v.T.Heading()
	}
	if !m.NameInFlight {
		c.Text(SettingsTitleX(r, lang)-r.X, 0, title, titleStyle)
	}

	body := widget.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: r.H - 2}
	if body.H <= 0 {
		return
	}
	catW := minInt(settingsCatW, body.W/3)
	left := widget.Rect{X: body.X, Y: body.Y, W: catW, H: body.H}
	right := widget.Rect{X: body.X + catW + settingsGap, Y: body.Y, W: body.W - catW - settingsGap, H: body.H}

	v.categories(s, left, m, lang)
	// The rule between the two columns.
	ruleX := body.X + catW + settingsGap/2
	for y := body.Y; y < body.Y+body.H; y++ {
		s.SetContent(ruleX, y, ruleGlyph(v.T), nil, v.T.BorderSoftStyle())
	}
	DrawNeonLine(s, v.T, widget.Rect{X: ruleX, Y: body.Y, W: 1, H: body.H}, true, m.CaretPreview.Elapsed, m.CaretMotion)
	if right.W > 0 {
		if a, ok := ActionAt(m.Nav.Cat); ok {
			v.actionNote(s, right, a, lang)
		} else {
			v.items(s, right, m, lang)
		}
	}
}

func ruleGlyph(t theme.Tokens) rune {
	if t.UnicodeBox {
		return '│'
	}
	return '|'
}

// categories draws the left column: block titles, and under each its categories.
// A blank row separates the blocks.
func (v SettingsPage) categories(s tcell.Screen, r widget.Rect, m SettingsPageModel, lang i18n.Lang) {
	c := widget.NewCanvas(s, v.T, r)
	y, idx := 0, 0
	for bi, b := range SettingsCatalog {
		if bi > 0 {
			y++ // the gap between blocks
		}
		c.Text(0, y, layout.Truncate(b.Title.Get(lang), r.W), v.T.Faint())
		y++
		for _, cat := range b.Categories {
			label := layout.Truncate(cat.Title.Get(lang), r.W-2)
			on := idx == m.Nav.Cat
			style := v.T.Muted()
			switch {
			case on && m.Focused && m.Nav.Level == LevelCategory:
				c.TextPadded(0, y, "", v.T.Selected())
				style = v.T.Selected()
			case on:
				// The open category stays marked while its items have the keyboard.
				style = v.T.Body()
				c.Text(0, y, "›", v.T.Accented())
			}
			c.Text(2, y, label, style)
			y++
			idx++
		}
	}
}

// actionNote draws what an account operation will do, in the right column, when
// the cursor rests on it.
func (v SettingsPage) actionNote(s tcell.Screen, r widget.Rect, a AccountAction, lang i18n.Lang) {
	c := widget.NewCanvas(s, v.T, r)
	for _, x := range AccountActions {
		if x.Action != a {
			continue
		}
		c.Text(0, 0, x.Title.Get(lang), v.T.Heading())
		for i, ln := range layout.Wrap(x.Note.Get(lang), minInt(r.W-1, 56)) {
			c.Text(1, 2+i, ln, v.T.Muted())
		}
		hint := i18n.ActionHint
		if a == ActionSwitchAccount {
			hint = i18n.SwitchHint
		}
		c.Text(1, 2+len(layout.Wrap(x.Note.Get(lang), minInt(r.W-1, 56)))+1, hint.Get(lang), v.T.Accented())
	}
}

// items draws the settings and reserves the bottom for the shared preview.
func (v SettingsPage) items(s tcell.Screen, r widget.Rect, m SettingsPageModel, lang i18n.Lang) {
	cats := Categories()
	if m.Nav.Cat < 0 || m.Nav.Cat >= len(cats) {
		return
	}
	cat := cats[m.Nav.Cat]
	c := widget.NewCanvas(s, v.T, r)
	labelW := minInt(settingsLabelW, r.W/2)
	valueX := labelW + 2
	// While choosing, the page is drawn exactly as when the item is selected:
	// the candidates open as a fan over it (spec tui-settings / 选择模式).
	choosing := Choosing(m)

	first := ItemsRow
	titleStyle := v.T.Heading()
	// The title stays on the first row: the list scrolls under it.
	c.Text(0, 0, cat.Title.Get(lang), titleStyle)
	for i, it := range cat.Items {
		y := first + i
		if y >= r.H {
			break
		}
		on := m.Focused && (m.Nav.Level == LevelItem || choosing) && i == m.Nav.Item
		label := layout.Truncate(it.Label.Get(lang), labelW)
		val := ""
		if m.Value != nil {
			val = layout.Truncate(m.Value(it.ID), r.W-valueX-1)
		}
		labelStyle, valStyle := v.T.Body(), v.T.Muted()
		if it.Kind == SettingReadOnly {
			labelStyle, valStyle = v.T.Muted(), v.T.Faint()
		}
		switch {
		case on:
			c.TextPadded(0, y, "", v.T.Selected())
			labelStyle, valStyle = v.T.Selected(), v.T.SelectedMuted()
		}
		c.Text(1, y, label, labelStyle)
		if val != "" {
			c.Text(valueX, y, val, valStyle)
		}
		if i == m.Nav.Item && m.Drawn != nil {
			m.Drawn.Item = widget.Rect{X: r.X, Y: r.Y + y, W: r.W, H: 1}
			m.Drawn.Value = widget.Rect{X: r.X + valueX, Y: r.Y + y, W: maxInt(1, layout.StringWidth(val)), H: 1}
		}
	}

	if cat.Preview {
		itemRows := 0
		for _, category := range cats {
			if category.Preview {
				itemRows = max(itemRows, len(category.Items))
			}
		}
		pw := min(r.W, 60)
		ph := min(previewMaxH, r.H-first-itemRows-1)
		if pw >= previewMinW && ph >= previewMinH {
			pr := widget.Rect{
				X: r.X + (r.W-pw)/2,
				Y: r.Y + r.H - ph - 1,
				W: pw, H: ph,
			}
			MiniPreview{T: m.PreviewT}.Render(s, pr, m.Preview, m.PreviewLang, m.CaretPreview, m.CaretMotion, m.SendPreview)
			if m.Drawn != nil {
				m.Drawn.Preview = pr
			}
		}
	}
}

// Choosing reports whether the page is in the choice mode with a wheel to draw.
func Choosing(m SettingsPageModel) bool {
	cats := Categories()
	if !m.Focused || m.Nav.Level != LevelChoose || m.Choices == nil ||
		m.Nav.Cat < 0 || m.Nav.Cat >= len(cats) {
		return false
	}
	return m.Nav.Item >= 0 && m.Nav.Item < len(cats[m.Nav.Cat].Items)
}

// ItemsRow is the row of a category's first item, counted from the top of the
// right column: the category's title, then wheelAbove rows kept free so that a
// wheel on the first item has its two candidates above it. The row under the
// title takes the third clear row's place: the title is not an item.
const ItemsRow = 1 + wheelAbove

// wheelAbove is how many candidates the wheel shows above and below the current
// one: the two fading steps.
const wheelAbove = 2

// MiniPreview is the small chat shown under the settings that change how chat
// looks. It is drawn with the same layout and drawing code as the real
// conversation, so what it shows is what the user will see.
type MiniPreview struct {
	T theme.Tokens
}

// previewConversation is the sample the preview shows: someone else's message, a
// time line, and the user's own reply.
func previewConversation(lang i18n.Lang) *client.Conversation {
	base := time.Date(2026, 1, 1, 20, 0, 0, 0, time.Local).UnixMilli()
	// The first message is long enough to reach the bubble's width cap, so the
	// width setting visibly changes it.
	other := "这是一句长一点的话，长到会碰到气泡的宽度上限"
	mine := "看起来不错"
	if lang == i18n.EN {
		other = "A longer line, long enough to reach the bubble width cap"
		mine = "Looks good"
	}
	cv := &client.Conversation{}
	cv.Messages = []protocol.Message{
		{ID: "p1", AuthorID: "them", AuthorName: "carol", Body: other, CreatedAt: base},
		{ID: "p2", AuthorID: previewMe, AuthorName: "me", Body: mine, CreatedAt: base + 26*60*1000},
	}
	return cv
}

const previewMe = "preview-me"

// Render draws the sample conversation and input in one frame.
func (v MiniPreview) Render(s tcell.Screen, r widget.Rect, lay Layout, lang i18n.Lang, effect CaretEffectModel, motion bool, send *SendEffectPreview) {
	c := widget.NewCanvas(s, v.T, r)
	c.Fill(v.T.Base())
	c.BoxTitle(i18n.PreviewTitle.Get(lang), v.T.BorderStyle(), v.T.Faint())
	inner := widget.Rect{X: r.X + 2, Y: r.Y + 1, W: r.W - 4, H: r.H - 2}
	if inner.Empty() {
		return
	}
	cv := previewConversation(lang)
	history, input := inner.TakeBottom(1)
	sample := layout.Truncate(i18n.CaretSample.Get(lang), max(0, input.W-3))
	var flight *MessageFlight
	if history.H >= 4 {
		history.H--
		widget.NewCanvas(s, v.T, inner.Row(history.H)).Rule(0, v.T.BorderSoftStyle())
	}
	if history.H >= 3 {
		if motion && send != nil {
			cv.Messages[1].Body = sample
			flight = send.flight(input, cv.Messages[1].ID, sample)
		}
		items := LayoutMessagesWith(cv.Messages, history.W, previewMe, cv.Messages[1].CreatedAt, lang, lay)
		start := max(0, TotalHeight(items)-history.H)
		Transcript{T: v.T}.drawWindow(s, history, items, start)
		if flight != nil {
			flight.findDestinations(s, history, items, start)
		}
	} else if !history.Empty() {
		widget.NewCanvas(s, v.T, history).Text(0, 0, cv.Messages[1].Body, v.T.Muted())
	}
	DrawStarlight(s, v.T, history, effect.Elapsed, motion)
	DrawRain(s, v.T, history, effect.Elapsed, motion)
	DrawNeonFrame(s, v.T, r, effect.Elapsed, motion)
	draft := []rune(sample)
	if motion && send != nil && history.H >= 3 {
		draft = nil
	}
	Composer{T: v.T}.renderInput(s, input, input, ComposerModel{
		Input: draft, Cursor: len(draft), CaretMotion: motion, Effect: effect,
	}, true, lang)
	if flight != nil {
		flight.Draw(s, v.T, inner, widget.Rect{})
	}
}
