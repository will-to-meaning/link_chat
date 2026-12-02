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
	shutdownStepReadTime  = 300 * time.Millisecond
	shutdownStepDonePause = 120 * time.Millisecond
	shutdownPaneTime      = shutdownStepReadTime
	shutdownPaneFold      = 90 * time.Millisecond
	shutdownItemStep      = time.Second / 30
	shutdownPanelsPercent = 90
	shutdownCardHeight    = 12
	completionPause       = 360 * time.Millisecond
	shutdownCRT           = 250 * time.Millisecond
	blackPause            = 65 * time.Millisecond
)

type dashboardTransition struct {
	started, stopping, finished    time.Time
	curtainAt                      time.Time
	progress                       int
	background                     shutdownFrame
	serviceRows                    int
	serviceStepAt, serviceResultAt time.Time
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
func (t *dashboardTransition) drawShutdown(screen tcell.Screen, d *dashboard, now time.Time, status server.ShutdownStatus) bool {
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
	if !d.still && t.serviceRows == 0 {
		w, h := screen.Size()
		if t.background.width != w || t.background.height != h || !t.background.captured {
			t.background.capture(screen, d, t.stopping)
			screen.Clear()
		}
		t.background.draw(screen, elapsed)
	}

	steps, sweeping := t.background.steps(elapsed, d.lang)
	if d.still {
		steps, sweeping = nil, false
	}
	done := !t.finished.IsZero()
	presentationDone := done && !sweeping
	var target int
	if sweeping {
		target = int(shutdownPanelsPercent * fraction(elapsed, t.background.duration))
	} else {
		progress, serviceSteps := shutdownServiceSteps(status, d.lang)
		target = progress
		if !d.still {
			serviceSteps, presentationDone = t.showServiceSteps(now, serviceSteps, done)
			if !presentationDone && len(serviceSteps) > 0 {
				target = min(target, serviceSteps[len(serviceSteps)-1].progress)
			}
		}
		steps = append(steps, serviceSteps...)
		if target < 100 && !d.still {
			target = shutdownPanelsPercent + (100-shutdownPanelsPercent)*target/100
		}
	}
	t.progress = max(t.progress, target)
	if presentationDone && t.curtainAt.IsZero() {
		t.curtainAt = now.Add(completionPause)
	}

	drawShutdownProgress(screen, t.progress, steps, elapsed, !d.still && !sweeping, d.lang)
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
	title        string
	users        bool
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
	rng := rand.New(rand.NewPCG(uint64(stoppedAt.UnixNano()), 0))
	slot := shutdownPaneTime
	for _, p := range scene {
		if p.bounds.Empty() {
			continue
		}
		pane := shutdownPane{bounds: p.bounds, title: p.title, users: p.users, decor: captureCells(screen, p.bounds, p.items)}
		for _, item := range p.items {
			if cells := captureCells(screen, item, nil); len(cells) > 0 {
				pane.items = append(pane.items, shutdownUnit{cells: cells})
			}
		}
		if pane.users {
			rng.Shuffle(len(pane.items), func(a, b int) { pane.items[a], pane.items[b] = pane.items[b], pane.items[a] })
		} else if len(pane.items) > 0 {
			slot = max(slot, shutdownPaneFold+time.Duration(len(pane.items)+1)*shutdownItemStep)
		}
		frame.panes = append(frame.panes, pane)
	}
	for i := range frame.panes {
		pane := &frame.panes[i]
		duration := slot
		if pane.users {
			needed := shutdownPaneFold + time.Duration(len(pane.items)+1)*shutdownItemStep
			duration = min(3*slot, max(slot, needed))
		}
		pane.closeAt = frame.duration
		if len(pane.items) > 0 {
			steps := time.Duration(len(pane.items) + 1)
			pane.closeAt += duration - shutdownPaneFold
			for j := range pane.items {
				pane.items[j].until = frame.duration + (duration-shutdownPaneFold)*time.Duration(j+1)/steps
			}
		}
		pane.end = frame.duration + duration
		frame.duration = pane.end
	}
}

type shutdownStepState int

const (
	shutdownStepActive shutdownStepState = iota
	shutdownStepDone
	shutdownStepTimedOut
	shutdownStepWarning
	shutdownStepFailed
)

type shutdownStep struct {
	label        string
	pendingLabel string
	state        shutdownStepState
	progress     int
}

// Keep the presentation one step at a time even when teardown has already
// advanced by several stages. The real result still controls when a line can
// stop showing an ellipsis.
func (t *dashboardTransition) showServiceSteps(now time.Time, steps []shutdownStep, finished bool) ([]shutdownStep, bool) {
	if t.serviceRows == 0 {
		t.serviceRows, t.serviceStepAt = 1, now
	}
	if t.serviceRows < len(steps) && !t.serviceResultAt.IsZero() && now.Sub(t.serviceResultAt) >= shutdownStepDonePause {
		t.serviceRows++
		t.serviceStepAt, t.serviceResultAt = now, time.Time{}
	}
	shown := steps[:min(t.serviceRows, len(steps))]
	current := &shown[len(shown)-1]
	if current.state != shutdownStepActive && now.Sub(t.serviceStepAt) >= shutdownStepReadTime {
		if t.serviceResultAt.IsZero() {
			t.serviceResultAt = now
		}
	} else {
		if current.pendingLabel != "" {
			current.label = current.pendingLabel
		}
		current.state = shutdownStepActive
	}
	return shown, finished && len(shown) == len(steps) && current.state != shutdownStepActive
}

func (frame shutdownFrame) steps(elapsed time.Duration, lang i18n.Lang) ([]shutdownStep, bool) {
	steps := make([]shutdownStep, 0, len(frame.panes))
	for _, pane := range frame.panes {
		if elapsed < pane.end {
			return append(steps, shutdownStep{label: pane.detail(elapsed, lang)}), true
		}
		steps = append(steps, shutdownStep{label: pane.title, state: shutdownStepDone})
	}
	return steps, false
}

func (pane shutdownPane) detail(elapsed time.Duration, lang i18n.Lang) string {
	if len(pane.items) == 0 || elapsed >= pane.closeAt {
		return pane.title
	}
	removed := 0
	for _, item := range pane.items {
		if elapsed >= item.until {
			removed++
		}
	}
	label := tr(lang, "正在移除频道 %d/%d", "Removing channels %d/%d")
	if pane.users {
		label = tr(lang, "正在移除用户 %d/%d", "Removing users %d/%d")
	}
	return fmt.Sprintf(label, removed, len(pane.items))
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
func shutdownServiceSteps(status server.ShutdownStatus, lang i18n.Lang) (int, []shutdownStep) {
	phase := status.Phase
	aborted := phase == server.ShutdownGraceExpired
	if aborted {
		phase = server.ShutdownDraining
		if status.JobsLate {
			phase = server.ShutdownStoppingJobs
		}
	}
	stages := []struct {
		phase    server.ShutdownPhase
		progress int
		label    string
	}{
		{server.ShutdownRunning, 10, tr(lang, "准备关停", "Prepare shutdown")},
		{server.ShutdownNotifying, 22, tr(lang, "通知客户端", "Notify clients")},
		{server.ShutdownStoppingHTTP, 42, tr(lang, "关闭 HTTP 监听", "Close HTTP listener")},
		{server.ShutdownDraining, 72, tr(lang, "等待现有连接退出", "Drain connections")},
		{server.ShutdownStoppingJobs, 82, tr(lang, "停止后台任务", "Stop background jobs")},
		{server.ShutdownSyncingStorage, 95, tr(lang, "同步 SQLite 写入", "Checkpoint SQLite writes")},
		{server.ShutdownClosingStorage, 99, tr(lang, "关闭数据库", "Close database")},
	}
	var steps []shutdownStep
	progress := 10
	for _, stage := range stages {
		if phase < stage.phase {
			break
		}
		progress = stage.progress
		step := shutdownStep{label: stage.label, progress: stage.progress}
		if phase > stage.phase {
			step.state = shutdownStepDone
		}
		if status.Forced && stage.phase == server.ShutdownDraining {
			step.pendingLabel = step.label
			step.label = tr(lang, "连接等待超时", "Connection drain timed out")
			step.state = shutdownStepTimedOut
		}
		if status.JobsLate && stage.phase == server.ShutdownStoppingJobs {
			step.pendingLabel = step.label
			step.label = tr(lang, "后台任务等待超时", "Background jobs exceeded grace period")
			step.state = shutdownStepTimedOut
		}
		if status.CheckpointFailed && stage.phase == server.ShutdownSyncingStorage {
			step.pendingLabel = step.label
			step.label = tr(lang, "SQLite 同步未完成", "SQLite checkpoint incomplete")
			step.state = shutdownStepWarning
		}
		if phase == server.ShutdownStorageFailed && stage.phase == server.ShutdownClosingStorage {
			step.state = shutdownStepFailed
		}
		steps = append(steps, step)
	}
	if aborted {
		return 89, append(steps, shutdownStep{
			label: tr(lang, "关停超时，仍有操作未排空", "Shutdown deadline exceeded"),
			state: shutdownStepFailed, progress: 89,
		})
	}
	if phase == server.ShutdownStorageClosed {
		progress = 100
	}
	return progress, steps
}

func drawShutdownProgress(screen tcell.Screen, percent int, steps []shutdownStep, elapsed time.Duration, waitingPulse bool, lang i18n.Lang) {
	w, h := screen.Size()
	if w < 1 || h < 1 {
		return
	}
	if w < 16 || h == 1 {
		centerText(screen, 0, w, h/2, fmt.Sprintf("%d%%", percent), accent.Bold(true))
		return
	}

	withCard := func(style tcell.Style) tcell.Style {
		return style.Background(dashboardBlack)
	}
	cardWidth := min(58, w-2)
	cardX := (w - cardWidth) / 2
	cardHeight := min(shutdownCardHeight, h)
	top := (h - cardHeight) / 2
	barY := top
	if cardHeight >= 4 {
		barY++
	}
	card := withCard(tcell.StyleDefault)
	for y := top; y < top+cardHeight; y++ {
		screen.PutStrStyled(cardX, y, strings.Repeat(" ", cardWidth), card)
	}
	barWidth := cardWidth - 9
	barX := cardX + 2
	track := withCard(tcell.StyleDefault.Foreground(tcell.NewHexColor(0x415469)))
	drawRule(screen, barX, barY, barWidth, track)
	screen.PutStrStyled(cardX+cardWidth-6, barY, fmt.Sprintf("%4d%%", percent), withCard(accent.Bold(true)))
	filled := barWidth * percent / 100
	if filled > 0 {
		drawRule(screen, barX, barY, filled-1, withCard(accent.Bold(true)))
		drawRule(screen, barX+filled-1, barY, 1, withCard(bright.Bold(true)))
	}
	if waitingPulse && percent < 100 && filled < barWidth {
		// A low-contrast pulse indicates a live wait on the unfilled track.
		remaining := barWidth - filled
		head := int(elapsed/(65*time.Millisecond)) % remaining
		drawRule(screen, barX+filled+head, barY, 1, withCard(muted))
	}
	firstRow := barY + 1
	if cardHeight >= 5 {
		firstRow++
	}
	visible := top + cardHeight - firstRow
	for i, step := range steps[max(0, len(steps)-visible):] {
		labelStyle := withCard(bright)
		status, statusStyle := "...", withCard(accent.Bold(true))
		switch step.state {
		case shutdownStepDone:
			status = tr(lang, " 完成", " DONE")
			statusStyle = withCard(tcell.StyleDefault.Foreground(tcell.ColorLightGreen).Bold(true))
			labelStyle = withCard(muted)
		case shutdownStepTimedOut:
			status = tr(lang, " 超时", " TIMEOUT")
			statusStyle = withCard(tcell.StyleDefault.Foreground(tcell.ColorYellow))
		case shutdownStepWarning:
			status = tr(lang, " 注意", " WARN")
			statusStyle = withCard(tcell.StyleDefault.Foreground(tcell.ColorYellow))
		case shutdownStepFailed:
			status = tr(lang, " 失败", " FAILED")
			statusStyle = withCard(tcell.StyleDefault.Foreground(tcell.ColorRed).Bold(true))
		}
		y := firstRow + i
		label := clipText(step.label, cardWidth-4-uniseg.StringWidth(status))
		screen.PutStrStyled(barX, y, label, labelStyle)
		screen.PutStrStyled(barX+uniseg.StringWidth(label), y, status, statusStyle)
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
