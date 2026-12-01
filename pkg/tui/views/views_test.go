package views

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/anim"
	"link-chat/pkg/tui/layout"
	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/widget"
)

// newScreen builds an offscreen screen of the given size.
func newScreen(t *testing.T, w, h int) tcell.SimulationScreen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	s.SetSize(w, h)
	t.Cleanup(s.Fini)
	return s
}

// rowText reads back one row as a string, which is how these tests assert what
// a user would actually see.
//
// Show() is called first: a simulation screen only publishes its drawable cells
// on Show, so reading before it would see an empty buffer rather than the frame
// the view just painted.
func rowText(s tcell.SimulationScreen, y, w int) string {
	s.Show()
	var b strings.Builder
	// A wide rune occupies two cells and the second is a continuation. The screen
	// itself reports each cell's width, so that is asked directly rather than
	// guessed from a width table: a guess is exactly what once made a narrow
	// marker glyph swallow the character after it.
	skip := 0
	for x := 0; x < w; x++ {
		if skip > 0 {
			skip--
			continue
		}
		r, _, _, width := s.GetContent(x, y)
		if r == 0 {
			r = ' '
		}
		b.WriteRune(r)
		if width == 2 {
			skip = 1
		}
	}
	return b.String()
}

func toks() theme.Tokens {
	return theme.NewTokens(theme.Ink, theme.ColorTrue, true)
}

// rowsOf builds sidebar rows for a set of conversations by way of a real
// AppState, so a test exercises the same grouping and ordering the app does
// instead of a hand-assembled row list.
func rowsOf(convs []*client.Conversation) []client.Row {
	st := client.NewAppState()
	for _, cv := range convs {
		c := st.EnsureConversation(cv.ID)
		c.Conversation = cv.Conversation
		c.Unread = cv.Unread
	}
	return st.SidebarRows()
}

// The list must show names, and the selected row must be a full-width highlight
// rather than a marker glyph (spec tui-design-system / 选中行整行高亮).
func TestListRendersNamesAndSelection(t *testing.T) {
	s := newScreen(t, 40, 14)
	lt := List{T: toks()}

	convs := []*client.Conversation{
		{Conversation: protocol.Conversation{ID: "a", Name: "general", Kind: "channel"}},
		{Conversation: protocol.Conversation{ID: "b", Name: "random", Kind: "channel"}},
	}
	rows := rowsOf(convs)
	sel := client.FirstSelectable(rows)
	r := widget.Rect{X: 0, Y: 0, W: 40, H: 14}
	lt.Render(s, r, ListModel{
		Rows: rows, Selected: sel, ActiveID: "a",
		Focus: client.FocusList, Username: "me",
	}, i18n.ZH)

	// The title row shows the sidebar's label.
	if got := rowText(s, 0, 40); !strings.Contains(got, "会话") {
		t.Fatalf("title missing: %q", got)
	}
	// Channels sit under their own header, after the (empty) direct-message block.
	genY, rndY := rowContaining(t, s, "general"), rowContaining(t, s, "random")
	if rndY != genY+1 {
		t.Fatalf("channels are not on consecutive rows: general=%d random=%d", genY, rndY)
	}
	// The header, then the section's "new" button, then the channels.
	if hy := rowContaining(t, s, "群聊"); hy != genY-2 {
		t.Fatalf("the channel header is on row %d, want just above the new button (%d)", hy, genY-2)
	}

	// The selected row must have a background across its whole width, which is
	// what "selection is a fill, not a glyph" means in practice.
	s.Show()
	cells, width, _ := s.GetContents()
	_, selBg, _ := toks().Selected().Decompose()
	filled := 0
	for x := 0; x < width; x++ {
		_, bg, _ := cells[genY*width+x].Style.Decompose()
		if bg == selBg {
			filled++
		}
	}
	if filled < width-1 {
		t.Fatalf("selection background covers %d of %d cells", filled, width)
	}
}

// rowContaining returns the first row of the screen whose text contains want, and
// fails the test if there is none. Tests locate content by what it says rather
// than by a fixed row number, so adding a header above does not break them.
func rowContaining(t *testing.T, s tcell.SimulationScreen, want string) int {
	t.Helper()
	_, h := s.Size()
	w, _ := s.Size()
	for y := 0; y < h; y++ {
		if strings.Contains(rowText(s, y, w), want) {
			return y
		}
	}
	t.Fatalf("no row contains %q", want)
	return -1
}

// Unread counts must appear and must not appear for the open conversation.
func TestListShowsUnreadCount(t *testing.T) {
	s := newScreen(t, 40, 14)
	lt := List{T: toks()}

	convs := []*client.Conversation{
		{Conversation: protocol.Conversation{ID: "a", Name: "general", Kind: "channel"}, Unread: 3},
	}
	rows := rowsOf(convs)
	lt.Render(s, widget.Rect{X: 0, Y: 0, W: 40, H: 14}, ListModel{
		Rows: rows, Selected: client.FirstSelectable(rows), ActiveID: "", Focus: client.FocusList,
	}, i18n.ZH)

	row := rowText(s, rowContaining(t, s, "general"), 40)
	if !strings.Contains(row, "3") {
		t.Fatalf("unread badge missing: %q", row)
	}
}

// The composer shows its placeholder when empty and the text when not.
func TestComposerShowsText(t *testing.T) {
	s := newScreen(t, 60, 6)
	cp := Composer{T: toks()}

	cp.Render(s, widget.Rect{X: 0, Y: 0, W: 60, H: 6}, ComposerModel{
		Focus: client.FocusInput, Placeholder: "message",
	}, i18n.ZH)
	whole := ""
	for y := 0; y < 6; y++ {
		whole += rowText(s, y, 60) + "\n"
	}
	if !strings.Contains(whole, "message") {
		t.Fatalf("placeholder missing:\n%s", whole)
	}

	s2 := newScreen(t, 60, 6)
	cp.Render(s2, widget.Rect{X: 0, Y: 0, W: 60, H: 6}, ComposerModel{
		Input: []rune("hello there"), Cursor: 5,
		Focus: client.FocusInput, Placeholder: "message",
	}, i18n.ZH)
	whole2 := ""
	for y := 0; y < 6; y++ {
		whole2 += rowText(s2, y, 60) + "\n"
	}
	if !strings.Contains(whole2, "hello there") {
		t.Fatalf("draft missing:\n%s", whole2)
	}
}

func TestComposerCaretStartsOnTheNewLine(t *testing.T) {
	s := newScreen(t, 60, 7)
	cp := Composer{T: toks()}
	draft := []rune("first\n\n第二行")
	cp.Render(s, widget.Rect{W: 60, H: 7}, ComposerModel{
		Input: draft, Cursor: len([]rune("first\n\n")), Focus: client.FocusInput,
	}, i18n.EN)
	r, _, style, _ := s.GetContent(4, 4)
	x, y, visible := s.GetCursor()
	if r != '第' || style != cp.T.Body() || !visible || x != 4 || y != 4 {
		t.Fatalf("expected a caret over the original text at the start of the third line, got %q and cursor (%d, %d, %t)", r, x, y, visible)
	}
}

func TestComposerCaretBreathesWithoutChangingShape(t *testing.T) {
	composer := Composer{T: toks()}
	s := newScreen(t, 60, 7)
	model := ComposerModel{
		Input: []rune("chat"), Cursor: 4, Focus: client.FocusInput,
		CaretMotion: true, Depth: anim.DepthTrue,
	}
	rect := widget.Rect{W: 60, H: 7}
	col, row := 8, 2
	composer.Render(s, rect, model, i18n.EN)
	first, _, firstStyle, _ := s.GetContent(col, row)
	model.Elapsed = 900 * time.Millisecond
	composer.Render(s, rect, model, i18n.EN)
	second, _, secondStyle, _ := s.GetContent(col, row)
	if first == ' ' || first != second || firstStyle == secondStyle {
		t.Fatalf("caret should change color without moving or hiding: %q / %q", first, second)
	}
	model.CaretMotion = false
	composer.Render(s, rect, model, i18n.EN)
	_, _, stillStyle, _ := s.GetContent(col, row)
	if stillStyle != firstStyle {
		t.Fatal("disabling motion did not restore the steady caret")
	}
}

func TestComposerEmptyOverwriteAndCaretEffect(t *testing.T) {
	composer := Composer{T: toks()}
	s := newScreen(t, 60, 7)
	rect := widget.Rect{W: 60, H: 7}
	model := ComposerModel{Focus: client.FocusInput, Placeholder: "type in a message", CaretMotion: true, Depth: anim.DepthTrue}
	composer.Render(s, rect, model, i18n.EN)
	r, _, _, _ := s.GetContent(4, 2)
	if r != 't' {
		t.Fatalf("empty composer should lead with its hint at the text position, got %q", r)
	}

	model.Input, model.Overwrite = []rune("car"), true
	composer.Render(s, rect, model, i18n.EN)
	letter, _, on, _ := s.GetContent(4, 2)
	model.Elapsed = 550 * time.Millisecond
	composer.Render(s, rect, model, i18n.EN)
	stillLetter, _, off, _ := s.GetContent(4, 2)
	if letter != 'c' || stillLetter != letter || on != composer.T.Accented().Underline(true) || off != composer.T.Body() {
		t.Fatal("overwrite underline did not blink while preserving the draft")
	}

	model.Overwrite, model.Cursor = false, 3
	composer.Render(s, rect, model, i18n.EN)
	if cell, _, _, _ := s.GetContent(8, 2); cell != ' ' {
		t.Fatal("the default caret should have no tail")
	}
	model.Effect.Name = "meteor"
	composer.Render(s, rect, model, i18n.EN)
	dot, _, _, _ := s.GetContent(8, 2)
	if dot == ' ' {
		t.Fatal("expected the selected effect directly after the caret")
	}
	model.Cursor = 2
	composer.Render(s, rect, model, i18n.EN)
	if cell, _, _, _ := s.GetContent(8, 2); cell != ' ' {
		t.Fatal("the effect should disappear when the caret moves inside the text")
	}

	model.Input = []rune(strings.Repeat("a", 54))
	model.Cursor, model.Overwrite, model.Elapsed = len(model.Input), true, 0
	composer.Render(s, rect, model, i18n.EN)
	blank, _, underline, _ := s.GetContent(4, 3)
	if blank != ' ' || underline != composer.T.Accented().Underline(true) {
		t.Fatalf("draft filling the row should show an underline on the next row, got %q", blank)
	}
	model.Input = append(model.Input, 'b')
	model.Overwrite = false
	composer.Render(s, rect, model, i18n.EN)
	x, y, visible := s.GetCursor()
	if !visible || x != 4 || y != 3 {
		t.Fatalf("expected insert caret at the start of the wrapped row, got (%d, %d, %t)", x, y, visible)
	}
}

func TestCaretEffectCatalogAndTypingReaction(t *testing.T) {
	for _, name := range protocol.SettingChoices(protocol.CaretEffectKey) {
		seen := false
		for step := range 64 {
			model := CaretEffectModel{Name: name, Elapsed: time.Duration(step) * CaretEffectFrameInterval, Preview: true}
			for _, mark := range caretEffectFrame(model, caretEffectWidth) {
				seen = seen || mark.glyph != 0
			}
		}
		if seen == (name == protocol.CaretEffectNone) {
			t.Errorf("effect %q rendered=%v", name, seen)
		}
	}
	star := CaretEffectModel{Name: "star", Elapsed: 500 * time.Millisecond, Seed: 12}
	previous := caretEffectFrame(star, caretEffectWidth)
	star.Elapsed += 6 * time.Second
	if next := caretEffectFrame(star, caretEffectWidth); next == previous {
		t.Error("star repeated its origin in the next cycle")
	}
	voice := CaretEffectModel{Name: "voice", Strength: .8}
	typing := caretEffectFrame(voice, caretEffectWidth)
	voice.TypingAge = time.Second
	settled := caretEffectFrame(voice, caretEffectWidth)
	if typing == settled {
		t.Fatal("voice animation did not react to typing")
	}
	for _, mark := range settled {
		if mark.glyph != '·' {
			t.Fatalf("voice animation stayed active after typing stopped: %+v", settled)
		}
	}
}

func TestCaretEffectsEnterAndLeaveSmoothly(t *testing.T) {
	const width = caretEffectWidth
	for name, frame := range map[string]func(int64, int, int64) [width]caretLight{
		"rain": caretRain, "ripple": caretRipple,
	} {
		previous := frame(0, width, 12)
		for tick := int64(1); tick < 168; tick++ {
			next := frame(tick, width, 12)
			for col := range next {
				delta := next[col].level - previous[col].level
				if delta < -.32 || delta > .32 {
					t.Errorf("%s jumped in brightness at tick %d, column %d: %.2f", name, tick, col, delta)
				}
			}
			previous = next
		}
	}
	var empty [width]caretLight
	if caretCar(0, width) != empty || caretCar(2*width+8, width) != empty ||
		caretCar(1, width)[0].glyph == 0 || caretCar(2*width+7, width)[width-1].glyph == 0 {
		t.Fatal("the car should enter through the left edge and clear the right edge")
	}
	baseline := caretECG(0, width)
	if caretECG(48, width) != baseline || caretECG(14, width) == baseline {
		t.Fatal("the ECG should sweep a pulse between matching baselines")
	}
}

// The login panel must show two fields, a button and both links, and must not
// offer the server address as a field (design.md decision 6).
func TestLoginDialogLayout(t *testing.T) {
	s := newScreen(t, 80, 30)
	d := Dialog{T: toks()}

	d.RenderLogin(s, 80, 30, LoginModel{
		Username: "alice", Focus: LoginFocusPassword,
		ServerShown: "ws://localhost:8100/ws",
	}, i18n.ZH)

	whole := ""
	for y := 0; y < 30; y++ {
		whole += rowText(s, y, 80) + "\n"
	}
	want := []string{
		i18n.LoginTitle.Get(i18n.ZH),
		i18n.LoginUsername.Get(i18n.ZH),
		i18n.LoginPassword.Get(i18n.ZH),
		i18n.LoginSubmit.Get(i18n.ZH),
		i18n.ForgotPassword.Get(i18n.ZH),
		i18n.RegisterNow.Get(i18n.ZH),
		"alice",
	}
	for _, w := range want {
		if !strings.Contains(whole, w) {
			t.Fatalf("login panel missing %q:\n%s", w, whole)
		}
	}
	// The server address must never be offered as a form field: it belongs in
	// configuration, and only appears as a hint after a failure.
	if strings.Contains(whole, "服务器") {
		t.Fatalf("login panel still shows a server field:\n%s", whole)
	}
}

// The links must be reachable and visibly distinct from the button.
func TestLoginFocusCyclesAllElements(t *testing.T) {
	seen := map[LoginFocus]bool{}
	f := LoginFocusUsername
	for i := 0; i < int(loginFocusCount); i++ {
		seen[f] = true
		f = f.Next()
	}
	if f != LoginFocusUsername {
		t.Fatalf("focus cycle does not return to start: %v", f)
	}
	if len(seen) != int(loginFocusCount) {
		t.Fatalf("cycle visited %d of %d elements", len(seen), loginFocusCount)
	}
	if LoginFocusUsername.Prev() != LoginFocusRegister {
		t.Fatal("reverse cycle is wrong")
	}
	if !LoginFocusUsername.IsField() || LoginFocusSubmit.IsField() {
		t.Fatal("IsField misclassifies elements")
	}
}

// Theme switching must reach every token a view uses.
func TestThemeSwitchChangesColours(t *testing.T) {
	ink := theme.NewTokens(theme.Ink, theme.ColorTrue, true)
	paper := theme.NewTokens(theme.Paper, theme.ColorTrue, true)

	if ink.Bg == paper.Bg {
		t.Fatal("themes share a background colour")
	}
	if ink.Text == paper.Text {
		t.Fatal("themes share a text colour")
	}
	// Selection must remain distinguishable from the background in both.
	for name, tk := range map[string]theme.Tokens{"ink": ink, "paper": paper} {
		if tk.SelectedBg == tk.Bg {
			t.Fatalf("%s: selection background equals page background", name)
		}
	}
}

// An unknown theme name must fall back rather than fail.
func TestUnknownThemeFallsBack(t *testing.T) {
	p, ok := theme.Resolve("does-not-exist")
	if ok {
		t.Fatal("unknown theme reported as known")
	}
	if p.Name != theme.Ink.Name {
		t.Fatalf("did not fall back to ink: %s", p.Name)
	}
}

// Narrow terminals must collapse rather than render an unusable sidebar
// (spec tui-chat-client / 窄屏折叠).
func TestNarrowLayoutCollapses(t *testing.T) {
	if w := layout.SidebarWidth(40); w >= 40 {
		t.Fatalf("sidebar consumed the whole narrow window: %d", w)
	}
	if layout.MinViewWidth >= 60 {
		t.Fatalf("collapse threshold suspiciously high: %d", layout.MinViewWidth)
	}
}
