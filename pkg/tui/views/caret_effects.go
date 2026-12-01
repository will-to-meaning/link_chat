package views

import (
	"math"
	"math/rand/v2"
	"time"

	"github.com/rivo/uniseg"

	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/anim"
	"link-chat/pkg/tui/theme"
	"link-chat/pkg/tui/widget"
)

type CaretEffectModel struct {
	Name      string
	Elapsed   time.Duration
	TypingAge time.Duration
	Strength  float64
	Seed      int64
	Preview   bool
}

const caretEffectWidth = 7
const CaretEffectFrameInterval = 125 * time.Millisecond

type caretLight struct {
	glyph    rune
	fallback rune
	level    float64
}

func (v Composer) drawCaretEffect(c *widget.Canvas, x, y int, m CaretEffectModel) {
	room := min(caretEffectWidth, c.Rect.W-x)
	if room < 2 || !protocol.IsVIPCaretEffect(m.Name) {
		return
	}
	for i, light := range caretEffectFrame(m, room) {
		if i >= room || light.glyph == 0 || light.level < .09 {
			continue
		}
		glyph := light.glyph
		if !v.T.UnicodeBox || uniseg.StringWidth(string(glyph)) != 1 || !c.S.CanDisplay(glyph, false) {
			glyph = light.fallback
			if glyph == 0 {
				glyph = caretEffectFallback(light.glyph)
			}
		}
		style := v.T.Accented()
		if v.T.ColorCap != theme.ColorMono && v.T.Bg.IsRGB() {
			color := anim.ShimmerColor(v.T.Bg, v.T.Accent, light.level, anim.Depth(v.T.ColorCap))
			style = style.Foreground(color)
		} else if light.level < .65 {
			style = style.Foreground(v.T.AccentSoft)
		}
		c.Text(x+i, y, string(glyph), style)
	}
}

func caretEffectFallback(glyph rune) rune {
	switch glyph {
	case '─', '⠉', '⠒', '⠤', '⣀', '▁', '▂':
		return '-'
	case '▃', '▄', '▅', '▆', '▇', '⡇':
		return '|'
	case '✦':
		return '*'
	}
	return '.'
}

// Neighboring cycles use different sets of positions so the origin always
// moves when there is room, while the seeded draw still varies within each set.
func caretEffectOrigin(r *rand.Rand, positions int, cycle, seed int64) int {
	if positions < 2 {
		return 0
	}
	parity := int((cycle + seed) & 1)
	return parity + 2*r.IntN((positions+1-parity)/2)
}

func caretEffectFrame(m CaretEffectModel, room int) [caretEffectWidth]caretLight {
	const cycleLength = 48
	ticks := int64(max(m.Elapsed, 0) / CaretEffectFrameInterval)
	cycle, step := ticks/cycleLength, int(ticks%cycleLength)
	layoutRand := rand.New(rand.NewPCG(uint64(m.Seed), uint64(cycle)))
	force := m.Strength * max(0, 1-m.TypingAge.Seconds()/.65)
	if m.Preview {
		force = .48 + .27*math.Sin(float64(ticks)*.71) + .15*math.Sin(float64(ticks)*.26)
	}

	var row [caretEffectWidth]caretLight
	put := func(i int, glyph rune, level float64) {
		if i >= 0 && i < room {
			row[i] = caretLight{glyph: glyph, level: level}
		}
	}
	switch m.Name {
	case "meteor":
		for _, start := range [...]int{0, 19 + layoutRand.IntN(8)} {
			age := step - start
			if age >= 0 && age < 2*(room+3) {
				head := age / 2
				put(head, '•', .72+.22*float64(age%2))
				put(head-1, '•', .46)
				put(head-2, '·', .23)
			}
		}
	case "aurora":
		span := min(room, 5)
		for i := 0; i < span; i++ {
			phase := 2 * math.Pi * (float64(step)/cycleLength - float64(i)/float64(span))
			put(i, '─', .22+.56*(1+math.Cos(phase))/2)
		}
	case "ripple":
		return caretRipple(ticks, room, m.Seed)
	case "star":
		first := caretEffectOrigin(layoutRand, room, cycle, m.Seed)
		second := (first + 1 + layoutRand.IntN(room-1)) % room
		for i, start := range [...]int{0, 15 + layoutRand.IntN(8), 33 + layoutRand.IntN(6)} {
			age := step - start
			if age < 0 || age >= 8 {
				continue
			}
			level := math.Sin(math.Pi * float64(age+1) / 9)
			pos := [...]int{first, second, (second + 1) % room}[i]
			if level >= .65 {
				put(pos, '✦', level)
			} else {
				put(pos, '·', level)
			}
		}
	case "cruise":
		const spriteWidth, pause = 8, 5
		pass := int64(2*room + spriteWidth + pause)
		gap := rand.New(rand.NewPCG(uint64(m.Seed), uint64(ticks/pass))).IntN(3)
		return caretCar(int(ticks%pass)-gap, room)
	case "voice":
		levels := [...]rune{'·', '▁', '▂', '▃', '▄', '▅', '▆', '▇'}
		// Every keystroke supplies a fresh shape, including multiple keys in
		// one frame. The level falls back to a quiet row when typing stops.
		reaction := rand.New(rand.NewPCG(uint64(m.Seed), uint64(ticks)+uint64(m.Elapsed-m.TypingAge)))
		for i := 0; i < room; i++ {
			height := min(7, int(force*float64(1+reaction.IntN(10))+.5))
			put(i, levels[height], .28+float64(height)*.1)
		}
	case "wave":
		runes := [...]rune{'⠉', '⠒', '⠤', '⣀', '⠤', '⠒'}
		for i := 0; i < room; i++ {
			level := (i - int(ticks/2)%len(runes) + len(runes)) % len(runes)
			light := .57 + .24*math.Sin(float64(ticks)*.13+float64(i)*.9)
			put(i, runes[level], light)
		}
	case "rain":
		return caretRain(ticks, room, m.Seed)
	case "heartbeat":
		return caretECG(step-layoutRand.IntN(10), room)
	}
	return row
}

// Rain uses an independent clock per column. Looking behind the current
// interval lets a drop finish falling even as the next interval begins.
func caretRain(tick int64, room int, seed int64) (row [caretEffectWidth]caretLight) {
	const interval = 19
	stages := [...]caretLight{
		{glyph: '⠈', level: .17}, {glyph: '⠈', level: .37}, {glyph: '⠐', level: .65},
		{glyph: '⠐', level: .84}, {glyph: '⠠', level: .92}, {glyph: '⢀', level: .81},
		{glyph: '⣀', level: .61}, {glyph: '⣀', level: .39}, {glyph: '⣀', level: .22},
		{glyph: '⣀', level: .11},
	}
	for col := 0; col < room; col++ {
		for block := tick/interval - 1; block <= tick/interval; block++ {
			rng := rand.New(rand.NewPCG(uint64(seed)+uint64(col), uint64(block)))
			start := block*interval + int64(rng.IntN(interval))
			age := tick - start
			if rng.IntN(8) != 0 && age >= 0 && age < int64(len(stages)) && stages[age].level > row[col].level {
				row[col] = stages[age]
			}
		}
	}
	return row
}

func caretRipple(tick int64, room int, seed int64) (row [caretEffectWidth]caretLight) {
	const interval, lifetime = 33, 25
	radiusLimit := min(2, (room-1)/2)
	for block := tick/interval - 1; block <= tick/interval; block++ {
		rng := rand.New(rand.NewPCG(uint64(seed), uint64(block)))
		center := radiusLimit + caretEffectOrigin(rng, room-2*radiusLimit, block, seed)
		age := tick - block*interval - int64(rng.IntN(8))
		if age < 0 || age > lifetime {
			continue
		}
		progress := float64(age) / lifetime
		radius := float64(radiusLimit) * (1 - math.Pow(1-progress, 1.6))
		envelope := .92 * math.Sin(math.Pi*progress)
		for col := 0; col < room; col++ {
			distance := math.Abs(float64(col - center))
			level := envelope * max(0, 1-math.Abs(distance-radius)/.92)
			if level > row[col].level {
				row[col] = caretLight{glyph: '•', level: level}
			}
		}
	}
	return row
}

// Each Braille cell is a 2×4 bitmap. Shifting by one pixel lets the car
// roll through the edges a half cell at a time.
var caretPixel = [4][2]rune{{1, 8}, {2, 16}, {4, 32}, {64, 128}}

func caretCar(step, room int) (row [caretEffectWidth]caretLight) {
	sprite := [...]string{"..###...", ".##.##..", "########", ".#....#."}
	left := step - len(sprite[0])
	fallback := "o/\\o"
	for col := 0; col < room; col++ {
		var pixels rune
		for y, line := range sprite {
			for bit := 0; bit < 2; bit++ {
				x := col*2 + bit - left
				if x >= 0 && x < len(line) && line[x] == '#' {
					pixels |= caretPixel[y][bit]
				}
			}
		}
		if pixels != 0 {
			index := min(len(fallback)-1, max(0, (col*2-left)/2))
			row[col] = caretLight{glyph: 0x2800 + pixels, fallback: rune(fallback[index]), level: .93}
		}
	}
	return row
}

func caretECG(step, room int) (row [caretEffectWidth]caretLight) {
	// The small P and T waves surround the sharp QRS spike. The trace enters
	// and leaves into the same dim baseline.
	trace := [...]int{2, 2, 1, 2, 2, 3, 0, 3, 2, 2, 1, 1, 2, 2}
	sample := func(x int) int {
		if x < 0 || x >= len(trace) {
			return 2
		}
		return trace[x]
	}
	left := step - len(trace)
	for col := 0; col < room; col++ {
		var pixels rune
		level := .32
		fallback := '-'
		for bit := 0; bit < 2; bit++ {
			x := col*2 + bit - left
			from, to := sample(x-1), sample(x)
			for y := min(from, to); y <= max(from, to); y++ {
				pixels |= caretPixel[y][bit]
			}
			if to != 2 || from != 2 {
				level, fallback = .95, '/'
			}
		}
		row[col] = caretLight{glyph: 0x2800 + pixels, fallback: fallback, level: level}
	}
	return row
}
