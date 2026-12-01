package views

import (
	"testing"
	"time"

	"link-chat/pkg/client"
	"link-chat/pkg/i18n"
	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/widget"
)

func TestSendFlightMovesWideLettersIntoTheActualMultilineBubble(t *testing.T) {
	s := newScreen(t, 80, 26)
	area := widget.Rect{X: 1, Y: 2, W: 78, H: 23}
	_, composer := ComposerRect(area, 2)
	transcript, _ := ComposerRect(area, 1)
	draft := []rune("好 A\n再见")
	origins := ComposerFlightOrigins(composer, draft, len(draft))
	if len(origins) != 4 || origins[2].y != origins[0].y+1 {
		t.Fatalf("missing source letters or line break: %+v", origins)
	}
	cv := &client.Conversation{Messages: []protocol.Message{
		{ID: "local", AuthorID: "me", Body: string(draft), CreatedAt: 1},
	}}
	tr := Transcript{T: toks()}
	render := func(age time.Duration) *MessageFlight {
		s.Clear()
		f := &MessageFlight{ID: "local", Style: protocol.SendScatter, Age: age, Origins: origins}
		tr.Render(s, transcript, TranscriptModel{Conversation: cv, UserID: "me", Flight: f, Layout: DefaultLayout}, i18n.ZH)
		f.Draw(s, tr.T, area, widget.Rect{})
		return f
	}
	f := render(0)
	if len(f.letters) != len(origins) || f.letters[0].width != 2 || f.letters[2].target.y != f.letters[0].target.y+1 {
		t.Fatalf("the flight did not target the real multiline bubble: %+v", f.letters)
	}
	origin := f.letters[0].origin
	target := f.letters[0].target
	if glyph, _, _, _ := s.GetContent(origin.x, origin.y); glyph != '好' {
		t.Fatalf("the wide letter should start in the composer, got %q", glyph)
	}
	if glyph, _, _, _ := s.GetContent(target.x, target.y); glyph != ' ' {
		t.Fatalf("the destination should be empty before landing, got %q", glyph)
	}
	f = render(letterAirTime)
	if glyph, _, _, _ := s.GetContent(target.x, target.y); glyph != '好' {
		t.Fatalf("the first letter should have landed, got %q", glyph)
	}
	last := f.letters[len(f.letters)-1].target
	render(MessageFlightDuration(protocol.SendScatter, len(origins)))
	if glyph, _, _, _ := s.GetContent(last.x, last.y); glyph != '见' {
		t.Fatalf("the last letter should have landed, got %q", glyph)
	}
}

func TestSendArcMovesAsAGroupAndTeleportUsesOnlyTheEndpoints(t *testing.T) {
	area := widget.Rect{W: 32, H: 16}
	s := newScreen(t, area.W, area.H)
	letters := []flyingLetter{
		{origin: LetterOrigin{2, 12, 'A'}, target: LetterOrigin{20, 4, 'A'}, width: 1},
		{origin: LetterOrigin{3, 12, 'B'}, target: LetterOrigin{23, 4, 'B'}, width: 1},
	}
	for i := range letters {
		letters[i].style = toks().Body()
	}
	render := func(style string, age time.Duration) {
		widget.NewCanvas(s, toks(), area).Fill(toks().Base())
		for _, l := range letters {
			s.SetContent(l.target.x, l.target.y, l.target.glyph, nil, l.style)
		}
		(&MessageFlight{Style: style, Age: age, letters: letters}).Draw(s, toks(), area, widget.Rect{})
	}
	render(protocol.SendArc, arcAirTime/2)
	aX, aY, bX, bY := -1, -1, -1, -1
	for y := range area.H {
		for x := range area.W {
			glyph, _, _, _ := s.GetContent(x, y)
			switch glyph {
			case 'A':
				aX, aY = x, y
			case 'B':
				bX, bY = x, y
			}
		}
	}
	if aX <= letters[0].origin.x || aX >= letters[0].target.x || aY != bY || bX-aX != 1 {
		t.Fatalf("the arc should move the letters together in their original formation: A(%d,%d) B(%d,%d)", aX, aY, bX, bY)
	}
	render(protocol.SendTeleport, letterLanding(protocol.SendTeleport, 0, len(letters)))
	for _, at := range []LetterOrigin{{20, 4, 'A'}, {3, 12, 'B'}, {2, 12, ' '}, {23, 4, ' '}} {
		if glyph, _, _, _ := s.GetContent(at.x, at.y); glyph != at.glyph {
			t.Fatalf("unexpected teleport cell at (%d,%d): %q, want %q", at.x, at.y, glyph, at.glyph)
		}
	}
}
