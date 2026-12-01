package views

import (
	"math"
	"math/rand/v2"
	"time"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/tui/anim"
	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/widget"
)

const ThemeDetailInterval = 180 * time.Millisecond
const RainFrameInterval = 100 * time.Millisecond

// DrawStarlight only uses untouched background cells. The star locations stay
// fixed as they twinkle, so reading and layout do not move with the animation.
func DrawStarlight(s tcell.Screen, t theme.Tokens, r widget.Rect, elapsed time.Duration, motion bool, excluded ...widget.Rect) {
	if t.Name != "starlight" {
		return
	}
	base := t.Base()
	for row := 0; row < r.H; row += 5 {
		for col := 0; col < r.W; col += 11 {
			n := uint32((r.X+col+1)*73856093) ^ uint32((r.Y+row+1)*19349663)
			n ^= n >> 13
			x, y := col+2+int(n%7), row+1+int((n>>8)%3)
			if x >= r.W-1 || y >= r.H {
				continue
			}
			x, y = r.X+x, r.Y+y
			blocked := false
			for _, box := range excluded {
				if x >= box.X && x < box.X+box.W && y >= box.Y && y < box.Y+box.H {
					blocked = true
					break
				}
			}
			cell, _, style, _ := s.GetContent(x, y)
			left, _, _, _ := s.GetContent(x-1, y)
			right, _, _, _ := s.GetContent(x+1, y)
			if blocked || cell != ' ' || style != base || left != ' ' || right != ' ' {
				continue
			}
			bright := .26
			if motion {
				period := float64(4 + n%6)
				angle := 2 * math.Pi * (elapsed.Seconds()/period + float64(n%127)/127)
				bright = .12 + .68*math.Pow((1+math.Cos(angle))/2, 4)
			}
			glyph := '·'
			switch {
			case !t.UnicodeBox:
				glyph = '.'
			case n%5 == 0 && (bright >= .5 || !motion):
				glyph = '✦'
			}
			color := t.AccentSoft
			if t.ColorCap == theme.ColorMono {
				if bright >= .5 {
					color = t.Accent
				}
			} else {
				color = anim.ShimmerColor(t.Bg, t.Accent, bright, anim.Depth(t.ColorCap))
			}
			s.SetContent(x, y, glyph, nil, base.Foreground(color))
		}
	}
}

// DrawRain lets each column group launch independently. A drop's timeline
// continues through impact, with a brief splash and an expanding ripple.
func DrawRain(s tcell.Screen, t theme.Tokens, r widget.Rect, elapsed time.Duration, motion bool, excluded ...widget.Rect) {
	if t.Name != "rain" || r.W < 3 || r.H < 3 {
		return
	}
	const laneWidth, rippleFrames = 8, 10
	fall := int64(r.H - 1)
	interval := max(int64(14), fall*2/3+7)
	tick := int64(max(0, elapsed) / RainFrameInterval)
	if !motion {
		tick = fall + rippleFrames/2
	}
	base := t.Base()
	paint := func(x, y int, glyph, fallback rune, level float64) {
		if x < r.X || x >= r.X+r.W || y < r.Y || y >= r.Y+r.H {
			return
		}
		for _, box := range excluded {
			if x >= box.X && x < box.X+box.W && y >= box.Y && y < box.Y+box.H {
				return
			}
		}
		cell, _, style, _ := s.GetContent(x, y)
		if cell != ' ' || style != base {
			return
		}
		if !t.UnicodeBox || !s.CanDisplay(glyph, false) {
			glyph = fallback
		}
		color := t.AccentSoft
		if t.ColorCap != theme.ColorMono {
			color = anim.ShimmerColor(t.Bg, t.Accent, level, anim.Depth(t.ColorCap))
		} else if level >= .5 {
			color = t.Accent
		}
		s.SetContent(x, y, glyph, nil, base.Foreground(color))
	}
	for lane := 0; lane < r.W; lane += laneWidth {
		span := min(laneWidth, r.W-lane)
		for block := max(0, tick-fall-rippleFrames-2*interval) / interval; block <= tick/interval; block++ {
			rng := rand.New(rand.NewPCG(uint64(lane)+0x713, uint64(block)))
			start := block*interval + int64(rng.IntN(int(interval)))
			if lane == 0 && block == 0 {
				start = 0
			}
			age := tick - start
			x := r.X + lane + rng.IntN(span)
			if age < 0 || age >= fall+rippleFrames {
				continue
			}
			for _, part := range []struct {
				offset int64
				glyph  rune
				level  float64
			}{{0, '╵', .75}, {1, '│', .46}, {2, '╷', .25}} {
				y := age - part.offset
				if y >= 0 && y < fall {
					paint(x, r.Y+int(y), part.glyph, '|', part.level)
				}
			}
			if age >= fall {
				splash := age - fall
				y := r.Y + r.H - 1
				if splash < 2 {
					paint(x, y, '✧', '*', .75-.2*float64(splash))
				}
				radius := 1 + int(splash/3)
				level := .58 * (1 - float64(splash)/rippleFrames)
				paint(x-radius, y, '⠤', '-', level)
				paint(x+radius, y, '⠤', '-', level)
			}
		}
	}
}

func DrawNeonFrame(s tcell.Screen, t theme.Tokens, r widget.Rect, elapsed time.Duration, motion bool) {
	if t.Name != "tech" || r.W < 2 || r.H < 2 {
		return
	}
	DrawNeonLine(s, t, r.Row(0), false, elapsed, motion)
	DrawNeonLine(s, t, r.Row(r.H-1), false, elapsed+2*time.Second, motion)
	for _, x := range []int{r.X, r.X + r.W - 1} {
		DrawNeonLine(s, t, widget.Rect{X: x, Y: r.Y, W: 1, H: r.H}, true, elapsed, motion)
	}
}

// DrawNeonLine lights only existing frame glyphs, keeping the ends brighter
// and moving a short highlight along the core of the line.
func DrawNeonLine(s tcell.Screen, t theme.Tokens, r widget.Rect, vertical bool, elapsed time.Duration, motion bool) {
	if t.Name != "tech" || r.Empty() {
		return
	}
	size := r.W
	if vertical {
		size = r.H
	}
	phase := float64(elapsed%(7*time.Second)) / float64(7*time.Second)
	center := phase*float64(size+14) - 7
	for i := range size {
		x, y := r.X+i, r.Y
		if vertical {
			x, y = r.X, r.Y+i
		}
		glyph, marks, style, _ := s.GetContent(x, y)
		switch glyph {
		case '─', '│', '-', '|', '┌', '┐', '└', '┘', '╭', '╮', '╰', '╯', '+':
		default:
			continue
		}
		level := .0
		if motion {
			level = .64 * max(0, 1-math.Abs(float64(i)-center)/7)
		}
		if i < 2 || size-1-i < 2 {
			level = max(level, .44)
		}
		color := t.Border
		if t.ColorCap == theme.ColorMono {
			if level >= .4 {
				color = t.Accent
			}
		} else {
			color = anim.ShimmerColor(t.Border, t.Accent, level, anim.Depth(t.ColorCap))
		}
		s.SetContent(x, y, glyph, marks, style.Foreground(color))
	}
}
