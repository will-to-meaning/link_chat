package live

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"

	"link-chat/pkg/i18n"
	"link-chat/pkg/server"
	"link-chat/pkg/tui/anim"
	"link-chat/pkg/tui/widget"
)

const (
	crtDuration           = 480 * time.Millisecond
	moduleDuration        = 720 * time.Millisecond
	shutdownBackgroundEnd = 1420 * time.Millisecond
	shutdownSweep         = 1550 * time.Millisecond
	completionPause       = 130 * time.Millisecond
	shutdownCRT           = 250 * time.Millisecond
	blackPause            = 65 * time.Millisecond
)

type dashboardTransition struct {
	started, stopping, finished time.Time
	curtainAt                   time.Time
	progress                    int
	background                  shutdownFrame
}

func fraction(elapsed, duration time.Duration) float64 {
	return min(1, max(0, float64(elapsed)/float64(duration)))
}

func (t *dashboardTransition) drawStartup(screen tcell.Screen, d *dashboard, now time.Time) bool {
	elapsed := now.Sub(t.started)
	if elapsed < crtDuration {
		drawCRT(screen, fraction(elapsed, crtDuration))
		return true
	}
	if elapsed < crtDuration+moduleDuration {
		d.drawModules(screen, now, fraction(elapsed-crtDuration, moduleDuration))
		return true
	}
	return false
}

// drawShutdown returns true after the final black frame has been held.
func (t *dashboardTransition) drawShutdown(screen tcell.Screen, d *dashboard, now time.Time, phase server.ShutdownPhase) bool {
	elapsed := max(0, now.Sub(t.stopping))
	if !t.curtainAt.IsZero() && !now.Before(t.curtainAt) {
		if d.still {
			return true
		}
		out := now.Sub(t.curtainAt)
		drawCRT(screen, 1-fraction(out, shutdownCRT))
		return out >= shutdownCRT+blackPause
	}

	screen.Clear()
	if !d.still {
		w, h := screen.Size()
		if t.background.width != w || t.background.height != h || !t.background.captured {
			t.background.capture(screen, d, t.stopping)
			screen.Clear()
		}
		t.background.draw(screen, elapsed)
	}

	done := !t.finished.IsZero()
	target, detail := shutdownCheckpoint(phase, d.lang)
	if done {
		target, detail = 100, tr(d.lang, "通信与存储已关闭", "Connections and storage are closed")
		if phase == server.ShutdownGraceExpired {
			detail = tr(d.lang, "连接等待超时，存储已关闭", "Connection drain timed out. Storage is closed.")
		}
	}
	// The sweep sets the presentation speed; the server still controls which
	// checkpoint may be shown, including the final 100 percent.
	clock := fraction(elapsed, max(shutdownSweep, t.background.duration))
	visual := int(100 * (.64*clock + .36*anim.EaseOutCubic(clock)))
	if d.still {
		visual = target
	}
	t.progress = min(target, max(t.progress, visual))
	if t.progress == 100 && t.curtainAt.IsZero() {
		t.curtainAt = now.Add(completionPause)
	}

	if !d.still && elapsed < t.background.duration {
		// Keep the progress caption clear of the usernames and channel boxes
		// until their own closing animations have finished.
		w, h := screen.Size()
		if h > 1 {
			label := fmt.Sprintf(tr(d.lang, "正在关停 %d%% · %s", "Shutting down %d%% · %s"), t.progress, detail)
			centerText(screen, 0, w, 1, label, accent.Bold(true))
		}
	} else {
		drawShutdownProgress(screen, t.progress, detail, elapsed, !d.still, d.lang)
	}
	screen.Show()
	return false
}

type shutdownFrame struct {
	width, height int
	captured      bool
	panes         []shutdownPane
	duration      time.Duration
}

type shutdownCell struct {
	x, y  int
	glyph string
	style tcell.Style
}

type shutdownUnit struct {
	cells []shutdownCell
	until time.Duration
}

type shutdownPane struct {
	bounds       widget.Rect
	decor        []shutdownCell
	items        []shutdownUnit
	closeAt, end time.Duration
}

func captureCells(screen tcell.Screen, bounds widget.Rect, exclude []widget.Rect) []shutdownCell {
	var cells []shutdownCell
	for y := bounds.Y; y < bounds.Y+bounds.H; y++ {
		for x := bounds.X; x < bounds.X+bounds.W; {
			glyph, style, width := screen.Get(x, y)
			excluded := false
			for _, r := range exclude {
				if x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
					excluded = true
					break
				}
			}
			if !excluded && glyph != "" && (glyph != " " || (style != tcell.StyleDefault && style != dashboardBase)) {
				cells = append(cells, shutdownCell{x, y, glyph, style})
			}
			x += max(1, width)
		}
	}
	return cells
}

func (frame *shutdownFrame) capture(screen tcell.Screen, d *dashboard, stoppedAt time.Time) {
	frame.width, frame.height = screen.Size()
	frame.captured = true
	frame.panes = nil
	frame.duration = 0

	display := *d
	display.links = nil
	scene := display.paint(screen, stoppedAt)
	userBounds := dashboardWorkspace(frame.width, frame.height).users
	weight := func(p workspacePane) int {
		if len(p.items) > 0 {
			if p.bounds == userBounds {
				return 4
			}
			return 3
		}
		return 1
	}
	totalWeight := 0
	for _, pane := range scene {
		if !pane.bounds.Empty() {
			totalWeight += weight(pane)
		}
	}
	rng := rand.New(rand.NewPCG(uint64(stoppedAt.UnixNano()), 0))
	for i, p := range scene {
		if p.bounds.Empty() {
			continue
		}
		pane := shutdownPane{bounds: p.bounds, decor: captureCells(screen, p.bounds, p.items)}
		for _, item := range p.items {
			if cells := captureCells(screen, item, nil); len(cells) > 0 {
				pane.items = append(pane.items, shutdownUnit{cells: cells})
			}
		}
		if i == 0 {
			rng.Shuffle(len(pane.items), func(a, b int) { pane.items[a], pane.items[b] = pane.items[b], pane.items[a] })
		}
		allocated := shutdownBackgroundEnd * time.Duration(weight(p)) / time.Duration(totalWeight)
		closeDuration := allocated
		if len(pane.items) > 0 {
			closeDuration = 140 * time.Millisecond
			step := max(time.Second/30, (allocated-closeDuration)/time.Duration(len(pane.items)+1))
			for j := range pane.items {
				pane.items[j].until = frame.duration + time.Duration(j+1)*step
			}
			pane.closeAt = frame.duration + time.Duration(len(pane.items)+1)*step
		} else {
			pane.closeAt = frame.duration
		}
		pane.end = pane.closeAt + closeDuration
		frame.panes = append(frame.panes, pane)
		frame.duration = pane.end
	}
}

func (frame shutdownFrame) draw(screen tcell.Screen, elapsed time.Duration) {
	drawCells := func(cells []shutdownCell) {
		for _, cell := range cells {
			screen.Put(cell.x, cell.y, cell.glyph, cell.style)
		}
	}
	for _, pane := range frame.panes {
		switch {
		case elapsed >= pane.end:
		case elapsed >= pane.closeAt:
			paintCRTEdges(screen, pane.bounds, 1-fraction(elapsed-pane.closeAt, pane.end-pane.closeAt))
		default:
			drawCells(pane.decor)
			for _, unit := range pane.items {
				if elapsed < unit.until {
					drawCells(unit.cells)
				}
			}
		}
	}
}
func shutdownCheckpoint(phase server.ShutdownPhase, lang i18n.Lang) (int, string) {
	switch phase {
	case server.ShutdownNotifying:
		return 22, tr(lang, "通知客户端并停止接收新连接", "Notifying clients and stopping new connections")
	case server.ShutdownStoppingHTTP:
		return 42, tr(lang, "正在关闭 HTTP 监听", "Closing the HTTP listener")
	case server.ShutdownDraining:
		return 72, tr(lang, "等待现有连接和请求退出", "Waiting for connections and requests to finish")
	case server.ShutdownDrained:
		return 95, tr(lang, "连接已退出，正在关闭数据存储", "Connections closed. Closing storage.")
	case server.ShutdownGraceExpired:
		return 95, tr(lang, "连接等待超时，正在关闭数据存储", "Connection drain timed out. Closing storage.")
	default:
		return 10, tr(lang, "正在准备关停", "Preparing shutdown")
	}
}

func drawShutdownProgress(screen tcell.Screen, percent int, detail string, elapsed time.Duration, moving bool, lang i18n.Lang) {
	w, h := screen.Size()
	if w < 1 || h < 1 {
		return
	}
	middle := h / 2
	title := fmt.Sprintf(tr(lang, "正在关停  %d%%", "Shutting down  %d%%"), percent)
	if percent == 100 {
		title = tr(lang, "关停完成  100%", "Shutdown complete  100%")
	}
	if h < 7 || w < 16 {
		centerText(screen, 0, w, max(0, middle-1), title, accent.Bold(true))
		if h >= 2 {
			centerText(screen, 0, w, middle, detail, bright)
		}
		return
	}

	background := dashboardBlack
	withCard := func(style tcell.Style) tcell.Style {
		return style.Background(background)
	}
	cardWidth := min(58, w-4)
	cardX := (w - cardWidth) / 2
	card := withCard(tcell.StyleDefault)
	for y := middle - 3; y <= middle+3; y++ {
		screen.PutStrStyled(cardX, y, strings.Repeat(" ", cardWidth), card)
	}
	centerText(screen, cardX, cardWidth, middle-2, title, withCard(accent.Bold(true)))
	barWidth := cardWidth - 8
	barX := (w - barWidth) / 2
	track := withCard(tcell.StyleDefault.Foreground(tcell.NewHexColor(0x415469)))
	drawRule(screen, barX, middle, barWidth, track)
	filled := barWidth * percent / 100
	if filled > 0 {
		drawRule(screen, barX, middle, filled-1, withCard(accent.Bold(true)))
		drawRule(screen, barX+filled-1, middle, 1, withCard(bright.Bold(true)))
	}
	if moving && elapsed >= shutdownSweep && percent < 100 && filled < barWidth {
		// A low-contrast pulse indicates a live wait on the unfilled track.
		remaining := barWidth - filled
		head := int(elapsed/(65*time.Millisecond)) % remaining
		drawRule(screen, barX+filled+head, middle, 1, withCard(muted))
	}
	centerText(screen, cardX, cardWidth, middle+1, detail, withCard(bright))
	if percent < 100 {
		centerText(screen, cardX, cardWidth, middle+2, fmt.Sprintf(tr(lang, "已用时 %.1f 秒", "Elapsed %.1f s"), elapsed.Seconds()), withCard(muted))
	}
}

func centerText(screen tcell.Screen, x, width, y int, text string, style tcell.Style) {
	text = runewidth.Truncate(text, width, "")
	screen.PutStrStyled(x+max(0, (width-uniseg.StringWidth(text))/2), y, text, style)
}

// drawCRT uses one openness value in both directions. At the center the two
// edges join into a flash, which narrows to a single point before going dark.
func drawCRT(screen tcell.Screen, openness float64) {
	screen.Fill(' ', tcell.StyleDefault.Background(tcell.ColorBlack))
	w, h := screen.Size()
	paintCRTEdges(screen, widget.Rect{W: w, H: h}, openness)
	screen.Show()
}

func paintCRTEdges(screen tcell.Screen, r widget.Rect, openness float64) {
	if openness <= 0 || r.Empty() {
		return
	}
	const flash = 0.25
	if openness < flash {
		length := max(1, int(math.Round(float64(r.W)*openness/flash)))
		drawRule(screen, r.X+(r.W-length)/2, r.Y+(r.H-1)/2, length, bright.Background(tcell.ColorBlack).Bold(true))
		return
	}
	spread := anim.EaseOutCubic((openness - flash) / (1 - flash))
	upper := int(math.Round(float64((r.H-1)/2) * (1 - spread)))
	lower := r.H - 1 - upper
	edge := accent.Background(tcell.ColorBlack).Bold(true)
	drawRule(screen, r.X, r.Y+upper, r.W, edge)
	if lower != upper {
		drawRule(screen, r.X, r.Y+lower, r.W, edge)
	}
}

func (d *dashboard) drawModules(screen tcell.Screen, now time.Time, openness float64) {
	panes := d.paint(screen, now)
	for i := range panes {
		pane := panes[(i+len(panes)-1)%len(panes)]
		visible := anim.EaseOutCubic((openness - 0.071*float64(i)) / 0.52)
		clipModule(screen, pane.bounds, visible)
		if visible < 1 {
			paintCRTEdges(screen, pane.bounds, visible)
		}
	}
	screen.Show()
}

// clipModule keeps a shrinking rectangle inside the module. Cells occupied by
// a wide glyph are cleared together when its glyph touches the clip edge.
func clipModule(screen tcell.Screen, r widget.Rect, visible float64) {
	if r.Empty() || visible >= 1 {
		return
	}
	width := int(math.Round(float64(r.W) * visible))
	height := int(math.Round(float64(r.H) * visible))
	left := r.X + (r.W-width)/2
	top := r.Y + (r.H-height)/2
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; {
			_, _, cells := screen.Get(x, y)
			cells = max(1, cells)
			if y < top || y >= top+height || x < left || x+cells > left+width {
				screen.PutStrStyled(x, y, strings.Repeat(" ", cells), dashboardBase)
			}
			x += cells
		}
	}
}
