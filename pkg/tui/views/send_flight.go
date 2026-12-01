package views

import (
	"math"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/anim"
	"link-chat/pkg/tui/layout"
	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/widget"
)

const (
	letterAirTime = 680 * time.Millisecond
	arcAirTime    = 920 * time.Millisecond
)

func letterStagger(count int) time.Duration {
	return min(72*time.Millisecond, 1080*time.Millisecond/time.Duration(max(1, count-1)))
}

func letterLanding(style string, index, count int) time.Duration {
	switch style {
	case protocol.SendArc:
		return arcAirTime
	case protocol.SendTeleport:
		return 80*time.Millisecond + time.Duration(index)*min(105*time.Millisecond, 1260*time.Millisecond/time.Duration(max(1, count-1)))
	}
	return letterAirTime + time.Duration(index)*letterStagger(count)
}

func MessageFlightDuration(style string, count int) time.Duration {
	return letterLanding(style, max(0, count-1), count)
}

type LetterOrigin struct {
	x, y  int
	glyph rune
}

type flyingLetter struct {
	origin, target LetterOrigin
	style          tcell.Style
	marks          []rune
	width          int
}

// MessageFlight is the drawing state for one acknowledged local send.
type MessageFlight struct {
	ID      string
	Style   string
	Age     time.Duration
	Origins map[int]LetterOrigin
	letters []flyingLetter
}

type SendEffectPreview struct {
	Style   string
	Elapsed time.Duration
}

func (p SendEffectPreview) flight(input widget.Rect, id, sample string) *MessageFlight {
	origins := make(map[int]LetterOrigin)
	visitLetters([]string{sample}, input.X+2, input.Y, func(index int, letter LetterOrigin) {
		origins[index] = letter
	})
	duration := MessageFlightDuration(p.Style, len(origins))
	// A brief hold lets the text be seen in the input, then again in the bubble.
	age := max(0, p.Elapsed)%(duration+1400*time.Millisecond) - 420*time.Millisecond
	return &MessageFlight{ID: id, Style: p.Style, Age: max(0, age), Origins: origins}
}

// ComposerFlightOrigins follows the same wrapping and scrolling as the
// focused composer. Ordinals ignore whitespace, which can wrap differently in
// the draft and in its message bubble.
func ComposerFlightOrigins(r widget.Rect, input []rune, cursor int) map[int]LetterOrigin {
	width, height := r.W-6, r.H-3
	if width <= 0 || height <= 0 || len(input) == 0 {
		return nil
	}
	lines, _, _, start := composerDraftWindow(input, cursor, width, height, true)
	origins := make(map[int]LetterOrigin)
	visitLetters(lines, r.X+4, r.Y+2-start, func(index int, letter LetterOrigin) {
		if letter.y >= r.Y+2 && letter.y < r.Y+2+height && letter.x+layout.RuneWidth(letter.glyph) <= r.X+4+width {
			origins[index] = letter
		}
	})
	return origins
}

func visitLetters(lines []string, left, top int, fn func(int, LetterOrigin)) {
	index := 0
	for row, line := range lines {
		x := left
		for _, glyph := range line {
			if glyph < 0x20 || glyph == 0x7f {
				continue
			}
			width := layout.RuneWidth(glyph)
			if width > 0 && !unicode.IsSpace(glyph) {
				fn(index, LetterOrigin{x: x, y: top + row, glyph: glyph})
				index++
			}
			x += width
		}
	}
}

func (f *MessageFlight) findDestinations(s tcell.Screen, view widget.Rect, items []Item, start int) {
	y := view.Y - start
	for _, item := range items {
		if item.Kind != ItemBubble || item.MessageID != f.ID {
			y += item.Height()
			continue
		}
		x := view.X + item.X
		if item.Boxed {
			x += bubbleBorder + bubblePad
			y += bubbleBorder
		}
		visitLetters(item.Lines, x, y, func(index int, target LetterOrigin) {
			origin, ok := f.Origins[index]
			if !ok || origin.glyph != target.glyph || target.y < view.Y || target.y >= view.Y+view.H ||
				target.x < view.X || target.x >= view.X+view.W {
				return
			}
			glyph, marks, style, width := s.GetContent(target.x, target.y)
			if glyph == target.glyph && width > 0 && target.x+width <= view.X+view.W {
				f.letters = append(f.letters, flyingLetter{origin, target, style, marks, width})
			}
		})
		return
	}
}

// Draw leaves landed letters in their normal transcript cells and paints the
// remaining ones after the composer, so they can cross either pane's border.
func (f *MessageFlight) Draw(s tcell.Screen, t theme.Tokens, area, protected widget.Rect) {
	count := len(f.letters)
	if count == 0 || !protocol.IsVIPSendEffect(f.Style) {
		return
	}
	// The arc translates the group's center as a unit. Its layout only
	// reflows near landing if the message bubble wraps differently.
	var centerDX, centerDY float64
	var shiftX, shiftY int
	if f.Style == protocol.SendArc {
		for _, letter := range f.letters {
			centerDX += float64(letter.target.x - letter.origin.x)
			centerDY += float64(letter.target.y - letter.origin.y)
		}
		centerDX /= float64(count)
		centerDY /= float64(count)
		left, top, right, bottom := area.X+area.W, area.Y+area.H, area.X, area.Y
		for i, letter := range f.letters {
			x, y, _ := f.position(letter, i, centerDX, centerDY)
			left, top = min(left, x), min(top, y)
			right, bottom = max(right, x+letter.width), max(bottom, y+1)
		}
		if right-left <= area.W {
			shiftX = max(area.X-left, min(0, area.X+area.W-right))
		}
		if bottom-top <= area.H {
			shiftY = max(area.Y-top, min(0, area.Y+area.H-bottom))
		}
	}
	for i, letter := range f.letters {
		if f.Age >= letterLanding(f.Style, i, count) {
			continue
		}
		for cell := 0; cell < letter.width; cell++ {
			s.SetContent(letter.target.x+cell, letter.target.y, ' ', nil, letter.style)
		}
	}
	for i, letter := range f.letters {
		if f.Age >= letterLanding(f.Style, i, count) {
			continue
		}
		x, y, tint := f.position(letter, i, centerDX, centerDY)
		x, y = x+shiftX, y+shiftY
		if x < area.X || x+letter.width > area.X+area.W || y < area.Y || y >= area.Y+area.H ||
			(!protected.Empty() && y >= protected.Y && y < protected.Y+protected.H) {
			continue
		}
		fg, _, _ := letter.style.Decompose()
		color := anim.Blend(fg, t.Accent, tint)
		s.SetContent(x, y, letter.target.glyph, letter.marks, t.Body().Foreground(color))
	}
}

func (f *MessageFlight) position(letter flyingLetter, index int, centerDX, centerDY float64) (x, y int, tint float64) {
	dx, dy := float64(letter.target.x-letter.origin.x), float64(letter.target.y-letter.origin.y)
	ease := func(p float64) float64 { return p * p * (3 - 2*p) }
	switch f.Style {
	case protocol.SendTeleport:
		return letter.origin.x, letter.origin.y, 0
	case protocol.SendArc:
		p := float64(f.Age) / float64(arcAirTime)
		arch := math.Sin(math.Pi * p)
		reflow := ease(max(0, (p-.68)/.32))
		x = letter.origin.x + int(math.Round(centerDX*ease(p)+(dx-centerDX)*reflow))
		y = letter.origin.y + int(math.Round(centerDY*ease(p)+(dy-centerDY)*reflow-3.5*arch))
		return x, y, .35 * arch
	default:
		age := f.Age - time.Duration(index)*letterStagger(len(f.letters))
		p := max(0, float64(age)/float64(letterAirTime))
		arch := math.Sin(math.Pi * p)
		x = letter.origin.x + int(math.Round(ease(p)*dx+arch*float64(index%5-2)))
		y = letter.origin.y + int(math.Round(ease(p)*dy-arch*(1.4+.45*float64(index%3))))
		return x, y, .6 * arch
	}
}
