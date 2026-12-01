package views

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/widget"
)

func TestStarlightTwinklesWithoutChangingTextOrReservedAreas(t *testing.T) {
	s := newScreen(t, 70, 20)
	tk := theme.NewTokens(theme.Starlight, theme.ColorTrue, true)
	if tk.Bg != tcell.NewHexColor(0) || tk.Surface != tk.Bg {
		t.Fatal("Starlight should use pure black for its background and surfaces")
	}
	area := widget.Rect{W: 70, H: 20}
	excluded := widget.Rect{X: 12, Y: 4, W: 20, H: 8}
	frame := func(elapsed time.Duration, motion bool) map[[2]int]tcell.Style {
		c := widget.NewCanvas(s, tk, area)
		c.Fill(tk.Base())
		c.Text(4, 6, "example text", tk.Body())
		DrawStarlight(s, tk, area, elapsed, motion, excluded)
		stars := make(map[[2]int]tcell.Style)
		for y := range area.H {
			for x := range area.W {
				char, _, style, _ := s.GetContent(x, y)
				if char == '·' || char == '✦' {
					if x >= excluded.X && x < excluded.X+excluded.W && y >= excluded.Y && y < excluded.Y+excluded.H {
						t.Fatalf("star over excluded region at %d,%d", x, y)
					}
					stars[[2]int{x, y}] = style
				}
			}
		}
		if !strings.Contains(rowText(s, 6, area.W), "example text") {
			t.Fatal("stars overpainted the message")
		}
		return stars
	}
	first, later := frame(0, true), frame(2*time.Second, true)
	if len(first) < 5 || len(first) != len(later) {
		t.Fatalf("expected sparse stars with steady positions: %d and %d", len(first), len(later))
	}
	different := false
	for point, style := range first {
		if _, ok := later[point]; !ok {
			t.Fatalf("a star moved from %v", point)
		}
		different = different || later[point] != style
	}
	if !different {
		t.Fatal("starlight did not twinkle")
	}
}

func TestRainFallsFromTopAndRipplesAtBottom(t *testing.T) {
	s := newScreen(t, 8, 12)
	tk := theme.NewTokens(theme.Rain, theme.ColorTrue, true)
	area := widget.Rect{W: 8, H: 12}
	frame := func(tick int) {
		c := widget.NewCanvas(s, tk, area)
		c.Fill(tk.Base())
		c.Text(0, 7, "message!", tk.Body())
		DrawRain(s, tk, area, time.Duration(tick)*RainFrameInterval, true)
		if got := rowText(s, 7, area.W); got != "message!" {
			t.Fatalf("rain covered text: %q", got)
		}
	}
	frame(0)
	x := strings.IndexRune(rowText(s, 0, area.W), '╵')
	if x < 0 {
		t.Fatal("the first drop did not start in the top row")
	}
	frame(5)
	if glyph, _, _, _ := s.GetContent(x, 5); glyph != '╵' {
		t.Fatalf("expected falling head, got %q", glyph)
	}
	frame(area.H - 1)
	if glyph, _, _, _ := s.GetContent(x, area.H-1); glyph != '✧' {
		t.Fatalf("expected impact at the bottom, got %q", glyph)
	}
	frame(area.H + 3)
	side := 1
	if x+2 >= area.W {
		side = -1
	}
	if glyph, _, _, _ := s.GetContent(x+side*2, area.H-1); glyph != '⠤' {
		t.Fatalf("expected a spreading ripple at the bottom, got %q", glyph)
	}
}

func TestTechNeonFrameKeepsLineGeometry(t *testing.T) {
	s := newScreen(t, 36, 10)
	tk := theme.NewTokens(theme.Tech, theme.ColorTrue, true)
	r := widget.Rect{X: 2, Y: 1, W: 28, H: 8}
	c := widget.NewCanvas(s, tk, r)
	c.BoxTitle("Title", tk.BorderStyle(), tk.Body())
	before := rowText(s, r.Y, 36)
	DrawNeonFrame(s, tk, r, 2*time.Second, true)
	if got := rowText(s, r.Y, 36); got != before {
		t.Fatalf("neon changed the frame or title glyphs: %q", got)
	}
	_, _, corner, _ := s.GetContent(r.X, r.Y)
	if corner == tk.BorderStyle() {
		t.Fatal("the tech frame did not light its corners")
	}
}
