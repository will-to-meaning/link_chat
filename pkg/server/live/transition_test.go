package live

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
	visual "github.com/will-to-meaning/terminal_visuals"

	"link-chat/pkg/i18n"
	"link-chat/pkg/server"
)

type shutdownTestSource struct {
	simulation    bool
	storageClosed atomic.Bool
}

func (*shutdownTestSource) SubscribeActivity(context.Context) <-chan server.Activity { return nil }
func (*shutdownTestSource) LiveSnapshot() (server.LiveSnapshot, error) {
	return server.LiveSnapshot{}, nil
}
func (s *shutdownTestSource) ShutdownStatus() server.ShutdownStatus {
	if s.storageClosed.Load() {
		return server.ShutdownStatus{Phase: server.ShutdownStorageClosed}
	}
	return server.ShutdownStatus{Phase: server.ShutdownDraining}
}
func (*shutdownTestSource) DashboardConnections() []server.OnlineConn       { return nil }
func (*shutdownTestSource) DashboardVIPExpiries() (map[string]int64, error) { return nil, nil }
func (*shutdownTestSource) DashboardChannelCounts([]string) (map[string]server.LiveChannel, error) {
	return nil, nil
}
func (s *shutdownTestSource) DashboardSimulation() (string, bool) {
	return "http://127.0.0.1:8100/admin/", s.simulation
}
func (s *shutdownTestSource) SetDashboardSimulation(enabled bool) { s.simulation = enabled }

func TestQuitKeepsDashboardUntilServerFinishes(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	screen.SetSize(80, 25)
	logs := NewLogSink()
	for i := range 40 {
		fmt.Fprintf(logs, "INF history-check-%03d\n", i)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	requested, finished, result := make(chan struct{}), make(chan error, 1), make(chan error, 1)
	opened := make(chan string, 2)
	source := &shutdownTestSource{}
	defer close(finished)
	go func() {
		result <- Run(ctx, screen, source, logs, func(address string) error {
			opened <- address
			return nil
		}, func() {
			cancel()
			close(requested)
		}, finished)
	}()
	post := func(key tcell.Key, r rune) {
		t.Helper()
		event := tcell.NewEventKey(key, r, tcell.ModNone)
		until := time.Now().Add(time.Second)
		for {
			err := screen.PostEvent(event)
			if err == nil {
				return
			}
			if err != tcell.ErrEventQFull || time.Now().After(until) {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitForText := func(text string, want bool) {
		t.Helper()
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			if strings.Contains(screenText(screen), text) == want {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("expected %q visibility %t", text, want)
	}
	post(tcell.KeyF1, 0)
	waitForText("展开系统日志", true)
	post(tcell.KeyEscape, 0)
	waitForText("展开系统日志", false)
	waitForText("确认关闭服务端", false)

	post(tcell.KeyF1, 0)
	waitForText("展开系统日志", true)
	post(tcell.KeyDown, 0)
	post(tcell.KeyEnter, 0)
	waitForText("S 返回", true)
	waitForText("history-check-039", true)
	waitForText("history-check-028", true)
	post(tcell.KeyPgDn, 0)
	waitForText("history-check-039", false)
	post(tcell.KeyEnd, 0)
	waitForText("history-check-000", true)
	post(tcell.KeyHome, 0)
	waitForText("history-check-039", true)
	post(tcell.KeyF1, 0)
	waitForText("收起系统日志", true)
	post(tcell.KeyDown, 0)
	post(tcell.KeyEnter, 0)
	waitForText("S 返回", false)
	post(tcell.KeyRune, 's')
	waitForText("history-check-028", true)
	post(tcell.KeyRune, 's')
	waitForText("S 返回", false)

	selectMenu := func(index int) {
		t.Helper()
		post(tcell.KeyF1, 0)
		for range index {
			post(tcell.KeyTab, 0)
		}
		post(tcell.KeyEnter, 0)
	}
	selectMenu(2)
	waitForText("已暂停", true)
	selectMenu(2)
	waitForText("已暂停", false)
	selectMenu(3)
	post(tcell.KeyBacktab, 0)
	post(tcell.KeyEnter, 0)
	waitForText("警告和错误", true)
	post(tcell.KeyEscape, 0)
	waitForText("警告和错误", false)
	selectMenu(4)
	waitForText("在线连接", true)
	post(tcell.KeyEscape, 0)
	waitForText("在线连接", false)
	selectMenu(5)
	waitForText("最近两分钟", true)
	post(tcell.KeyEscape, 0)
	waitForText("最近两分钟", false)
	selectMenu(6)
	selectMenu(7)
	waitForText("F1 Menu", true)
	post(tcell.KeyEscape, 0)
	waitForText("Confirm server shutdown", true)
	post(tcell.KeyEscape, 0)
	waitForText("Confirm server shutdown", false)
	selectMenu(7)
	waitForText("F1 菜单", true)
	waitForPage := func(want string) {
		t.Helper()
		select {
		case got := <-opened:
			if got != want {
				t.Fatalf("opened %q, want %q", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("did not open %q", want)
		}
	}
	selectMenu(9)
	waitForPage("http://127.0.0.1:8100/admin/")
	selectMenu(8)
	waitForText("关闭（当前）", true)
	post(tcell.KeyEnter, 0)
	waitForText("打开模拟页面", true)
	post(tcell.KeyTab, 0)
	post(tcell.KeyTab, 0)
	post(tcell.KeyEnter, 0)
	waitForPage("http://127.0.0.1:8100/admin/#simulation")
	selectMenu(8)
	waitForText("开启（当前）", true)
	post(tcell.KeyEnter, 0)
	waitForText("打开管理页面", true)
	waitForText("打开模拟页面", false)
	post(tcell.KeyEscape, 0)
	waitForText("模拟测试设置", false)

	post(tcell.KeyEscape, 0)
	waitForText("确认关闭服务端", true)
	post(tcell.KeyEnter, 0)
	waitForText("确认关闭服务端", false)
	select {
	case <-requested:
		t.Fatal("the default button should cancel shutdown")
	default:
	}
	post(tcell.KeyF1, 0)
	waitForText("展开系统日志", true)
	post(tcell.KeyEnter, 0)
	waitForText("确认关闭服务端", true)
	post(tcell.KeyRight, 0)
	post(tcell.KeyEnter, 0)
	select {
	case <-requested:
	case <-time.After(3 * time.Second):
		t.Fatal("confirm did not request shutdown")
	}
	select {
	case err := <-result:
		t.Fatalf("dashboard returned before the server finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	source.storageClosed.Store(true)
	finished <- nil
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("dashboard did not restore the terminal after shutdown")
	}
}

func TestQuitDialogDimsDashboardAndHighlightsSelection(t *testing.T) {
	const width, height = 80, 24
	screen := simulationScreen(t, width, height)
	d := dashboard{}
	paint := func(choice quitChoice) {
		d.paint(screen, time.Now())
		drawQuitDialog(screen, choice, -1, visual.ButtonSweepDuration, i18n.ZH)
	}
	palette := visual.PaletteFor("black")
	buttonY := (height-11)/2 + 6
	buttonColors := func(label rune) (tcell.Color, tcell.Color) {
		t.Helper()
		for x := range width {
			glyph, style, _ := screen.Get(x, buttonY)
			if glyph == string(label) {
				foreground, background, _ := style.Decompose()
				return foreground, background
			}
		}
		t.Fatalf("button %q is missing", label)
		return tcell.ColorDefault, tcell.ColorDefault
	}
	assertButton := func(label rune, color visual.RGB) {
		t.Helper()
		want := tcell.NewHexColor(int32(color))
		surface := tcell.NewHexColor(int32(palette.Surface))
		if fg, bg := buttonColors(label); fg != want || bg != surface {
			t.Fatalf("button %q colors = %v, %v; want %v, %v", label, fg, bg, want, surface)
		}
	}

	paint(quitCancel)
	if glyph, style, _ := screen.Get(1, 0); glyph != "实" || style != style.Dim(true) {
		t.Fatalf("expected a dimmed but visible dashboard, got %q with %v", glyph, style)
	}
	assertButton('取', palette.Accent)
	assertButton('关', palette.Muted)
	paint(quitConfirm)
	assertButton('关', palette.Danger)
	assertButton('取', palette.Muted)
}

func TestDashboardMenuFansOutFromLeft(t *testing.T) {
	const width, height = 80, 24
	screen := simulationScreen(t, width, height)
	now := time.Date(2026, 11, 27, 17, 25, 8, 0, time.Local)
	d := dashboard{}
	d.paint(screen, now)
	m := openDashboardMenu(now.Add(-time.Second), &d, false, menuNone)
	m.draw(screen, now)
	if direction := m.fanLayout(dashboardMenuArea(screen), m.selected, nil).Direction; direction != visual.FanRight {
		t.Fatalf("menu direction = %v, want right from the left edge", direction)
	}
	if junction, _, _ := screen.Get(0, height/2); junction != "├" {
		t.Fatalf("the menu should start at the left screen edge: %q", junction)
	}
	for x := 1; x <= 6; x++ {
		if connector, _, _ := screen.Get(x, height/2); connector != "─" {
			t.Fatalf("the connector should extend continuously from the edge, column %d: %q", x, connector)
		}
	}
	_, style, _ := screen.Get(width-1, height-1)
	_, background, _ := style.Decompose()
	if background != dashboardBlack {
		t.Fatal("background outside the menu should stay black")
	}
	if got := screenText(screen); !strings.Contains(got, "展开系统日志") || !strings.Contains(got, "17:25:08") {
		t.Fatalf("menu and clock should both be visible: %s", got)
	}
}

func TestCRTEdgesMeetAtTheCenter(t *testing.T) {
	const width, height = 40, 15
	screen := simulationScreen(t, width, height)
	litRows := func() []int {
		var rows []int
		for y := range height {
			glyph, _, _, _ := screen.GetContent(width/2, y)
			if glyph != ' ' {
				rows = append(rows, y)
			}
		}
		return rows
	}
	drawCRT(screen, 1)
	if rows := litRows(); len(rows) != 2 || rows[0] != 0 || rows[1] != height-1 {
		t.Fatalf("fully open edges: %v", rows)
	}
	drawCRT(screen, 0.43)
	if rows := litRows(); len(rows) != 2 || rows[0] <= 0 || rows[0]+rows[1] != height-1 {
		t.Fatalf("edges should move together symmetrically: %v", rows)
	}
	drawCRT(screen, 0.1)
	if rows := litRows(); len(rows) != 1 || rows[0] != height/2 {
		t.Fatalf("center flash: %v", rows)
	}
	drawCRT(screen, 0)
	if rows := litRows(); len(rows) != 0 {
		t.Fatalf("screen should be dark: %v", rows)
	}
	_, style, _ := screen.Get(width/2, height/2)
	_, background, _ := style.Decompose()
	if background != tcell.ColorBlack {
		t.Fatalf("dark frame has background %v", background)
	}
}

func TestDashboardModulesRevealInSequence(t *testing.T) {
	screen := simulationScreen(t, 80, 24)
	d := dashboard{}
	now := time.Now()
	d.drawModules(screen, now, 0)
	if got := strings.TrimSpace(screenText(screen)); got != "" {
		t.Fatalf("closed modules are visible: %s", got)
	}
	d.drawModules(screen, now, 0.22)
	if got := screenText(screen); !strings.Contains(got, "─") || strings.Contains(got, "系统") {
		t.Fatalf("expected the top rule before the system panel: %s", got)
	}
	d.drawModules(screen, now, 1)
	if got := screenText(screen); !strings.Contains(got, "实况") || !strings.Contains(got, "系统") {
		t.Fatalf("settled dashboard is missing modules: %s", got)
	}
}

func TestShutdownWaitsForTeardownBeforeShowingCompletion(t *testing.T) {
	screen := simulationScreen(t, 80, 24)
	now := time.Now()
	transition := dashboardTransition{started: now.Add(-time.Minute), stopping: now}
	d := dashboard{}

	progressStart := now.Add(2 * time.Second)
	waiting := progressStart.Add(10 * time.Second)
	for frame := progressStart; frame.Before(waiting); frame = frame.Add(shutdownItemStep) {
		transition.drawShutdown(screen, &d, frame, server.ShutdownStatus{Phase: server.ShutdownDraining})
	}
	if end := transition.drawShutdown(screen, &d, waiting, server.ShutdownStatus{Phase: server.ShutdownDraining}); end ||
		!strings.Contains(screenText(screen), "97%") || !strings.Contains(screenText(screen), "等待现有连接") ||
		strings.Contains(screenText(screen), "100%") {
		t.Fatalf("progress should wait for connections: %s", screenText(screen))
	}
	transition.finished = waiting.Add(time.Second)
	closed := server.ShutdownStatus{Phase: server.ShutdownStorageClosed, Forced: true}
	frame := transition.finished
	for deadline := frame.Add(5 * time.Second); transition.curtainAt.IsZero() && frame.Before(deadline); frame = frame.Add(shutdownItemStep) {
		transition.drawShutdown(screen, &d, frame, closed)
	}
	if transition.curtainAt.IsZero() || !strings.Contains(screenText(screen), "100%") || !strings.Contains(screenText(screen), "连接等待超时") {
		t.Fatalf("completion should describe the actual outcome: %s", screenText(screen))
	}
	closing := transition.curtainAt
	if end := transition.drawShutdown(screen, &d, closing, server.ShutdownStatus{Phase: server.ShutdownStorageClosed, Forced: true}); end ||
		strings.Contains(screenText(screen), "100%") {
		t.Fatalf("the completion panel should be cleared after its hold: %s", screenText(screen))
	}
	w, h := screen.Size()
	top, _, _, _ := screen.GetContent(w/2, 0)
	bottom, _, _, _ := screen.GetContent(w/2, h-1)
	if top != '─' || bottom != '─' {
		t.Fatalf("shutdown should start its last phase with two edge lines: %q, %q", top, bottom)
	}
	transition.drawShutdown(screen, &d, closing.Add(shutdownCRT/2), server.ShutdownStatus{Phase: server.ShutdownStorageClosed, Forced: true})
	var lines []int
	for y := range h {
		if r, _, _, _ := screen.GetContent(w/2, y); r == '─' {
			lines = append(lines, y)
		}
	}
	if len(lines) != 2 || lines[0] <= 0 || lines[0]+lines[1] != h-1 {
		t.Fatalf("shutdown lines should converge symmetrically: %v", lines)
	}
	if end := transition.drawShutdown(screen, &d, closing.Add(shutdownCRT+blackPause), server.ShutdownStatus{Phase: server.ShutdownStorageClosed, Forced: true}); !end ||
		strings.TrimSpace(screenText(screen)) != "" {
		t.Fatalf("terminal should end on a black frame: %s", screenText(screen))
	}
}

func TestShutdownClosesWholeUnitsOnePaneAtATime(t *testing.T) {
	screen := simulationScreen(t, 120, 32)
	now := time.Unix(1700000042, 0)
	d := dashboard{users: make(map[string]server.LiveUser), channels: map[string]channelBox{"one": {"alpha", now}, "two": {"beta", now}}}
	names := []string{"user-aa", "user-bb", "user-cc", "user-dd", "user-ee", "user-ff"}
	for _, name := range names {
		d.users[name] = server.LiveUser{ActivityUser: server.ActivityUser{ID: name, Name: name}}
	}
	timeline := dashboardTransition{started: now.Add(-time.Minute), stopping: now, finished: now}
	timeline.drawShutdown(screen, &d, now, server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
	if text := screenText(screen); !strings.Contains(text, "0%") || !strings.Contains(text, "正在移除用户 0/6") {
		t.Fatalf("the dashboard and progress should share the initial frame: %s", screenText(screen))
	}
	w, h := screen.Size()
	barY := (h-shutdownCardHeight)/2 + 1
	if bar, _, _, _ := screen.GetContent(w/2, barY); bar != '─' {
		t.Fatalf("progress bar should start in the center: %q", bar)
	}
	users, channels := timeline.background.panes[0], timeline.background.panes[1]
	units := users.items
	if len(units) != len(names) || len(channels.items) != 2 {
		t.Fatalf("expected individual occupants: users=%d channels=%d", len(units), len(channels.items))
	}
	slot := channels.end - users.end
	if users.end <= slot || users.end >= 3*slot {
		t.Fatalf("six users should take between one and three slots: %v vs %v", users.end, slot)
	}
	for i, pane := range timeline.background.panes[2:] {
		prior := timeline.background.panes[i+1].end
		if pane.end-prior != slot {
			t.Fatalf("panel %q takes %v; want %v", pane.title, pane.end-prior, slot)
		}
	}
	var order []string
	for _, unit := range units[:len(names)] {
		var name strings.Builder
		for _, cell := range unit.cells {
			name.WriteString(cell.glyph)
		}
		order = append(order, name.String())
	}
	if strings.Join(order, ",") == strings.Join(names, ",") {
		t.Fatalf("users should be shuffled, got %v", order)
	}
	timeline.drawShutdown(screen, &d, now.Add(units[0].until), server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
	if text := screenText(screen); !strings.Contains(text, "正在移除用户 1/6") {
		t.Fatalf("the user disappearance and progress caption disagree: %s", text)
	}
	// Inspect the underlying animation for usernames behind the central card.
	screen.Clear()
	timeline.background.draw(screen, units[0].until)
	for _, cell := range units[0].cells {
		if got, _, _ := screen.Get(cell.x, cell.y); got != " " {
			t.Fatalf("first username should disappear as a whole, cell %q remains", got)
		}
	}
	for _, cell := range units[1].cells {
		if got, style, _ := screen.Get(cell.x, cell.y); got != cell.glyph || style != cell.style {
			t.Fatalf("surviving username changed: got %q instead of %q", got, cell.glyph)
		}
	}
	timeline.drawShutdown(screen, &d, now.Add(users.end), server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
	if want := int(shutdownPanelsPercent * fraction(users.end, timeline.background.duration)); timeline.progress != want {
		t.Fatalf("progress at the end of the users panel is %d%%; want %d%%", timeline.progress, want)
	}
	if text := screenText(screen); strings.Contains(text, "user-") || !strings.Contains(text, "#alpha") ||
		!strings.Contains(text, "正在移除频道 0/2") {
		t.Fatalf("the user pane should close before the channel pane: %s", text)
	}
	corner, _, _, _ := screen.GetContent(channels.bounds.X, channels.bounds.Y)
	if corner != '╭' {
		t.Fatal("the channel pane should keep its frame while the channels disappear")
	}
	timeline.drawShutdown(screen, &d, now.Add(channels.items[0].until), server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
	if text := screenText(screen); strings.Contains(text, "#alpha") || !strings.Contains(text, "#beta") {
		t.Fatalf("the first channel should disappear on its own: %s", text)
	}
	timeline.drawShutdown(screen, &d, now.Add(channels.closeAt+(channels.end-channels.closeAt)/2), server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
	x := channels.bounds.X + channels.bounds.W/2
	lineCount := 0
	for y := channels.bounds.Y; y < channels.bounds.Y+channels.bounds.H; y++ {
		if cell, _, _, _ := screen.GetContent(x, y); cell == '─' {
			lineCount++
		}
	}
	if lineCount != 2 {
		t.Fatalf("channel pane CRT should have two lines, got %d", lineCount)
	}
	for i, small := range timeline.background.panes[2:] {
		if len(small.items) != 0 {
			t.Fatal("small panes close without item-by-item removal")
		}
		timeline.drawShutdown(screen, &d, now.Add(timeline.background.panes[i+1].end), server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
		if text := screenText(screen); !strings.Contains(text, small.title) || strings.Contains(text, "100%") {
			t.Fatalf("wrong progress caption for %s: %s", small.title, text)
		}
	}
	timeline.drawShutdown(screen, &d, now.Add(timeline.background.duration), server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
	if text := screenText(screen); strings.Contains(text, "实况") || strings.Contains(text, "100%") ||
		!strings.Contains(text, "准备关停...") || strings.Contains(text, "关闭数据库") {
		t.Fatalf("the first service step should appear alone: %s", text)
	}
	frame := now.Add(timeline.background.duration)
	for deadline := frame.Add(5 * time.Second); timeline.curtainAt.IsZero() && frame.Before(deadline); frame = frame.Add(shutdownItemStep) {
		timeline.drawShutdown(screen, &d, frame, server.ShutdownStatus{Phase: server.ShutdownStorageClosed})
	}
	if text := screenText(screen); timeline.curtainAt.IsZero() ||
		!strings.Contains(text, "100%") || !strings.Contains(text, "关闭数据库 完成") {
		t.Fatalf("the last operation should finish before the final screen closes: %s", text)
	}
	if bar, _, _, _ := screen.GetContent(w/2, barY); bar != '─' {
		t.Fatalf("completion bar moved off its original row: %q", bar)
	}
	blackFrame := timeline.curtainAt.Add(shutdownCRT + blackPause)
	if !timeline.drawShutdown(screen, &d, blackFrame, server.ShutdownStatus{Phase: server.ShutdownStorageClosed}) {
		t.Fatal("fast shutdown should end on the final black frame")
	}
}

func TestShutdownRevealsServiceResultsOneAtATime(t *testing.T) {
	var transition dashboardTransition
	now := time.Unix(1700000042, 0)
	show := func(at time.Time, phase server.ShutdownPhase) ([]shutdownStep, bool) {
		_, steps := shutdownServiceSteps(server.ShutdownStatus{Phase: phase}, i18n.ZH)
		return transition.showServiceSteps(at, steps, phase == server.ShutdownStorageClosed)
	}
	closing, done := show(now, server.ShutdownRunning)
	if done || len(closing) != 1 || closing[0].state != shutdownStepActive {
		t.Fatalf("unexpected initial step: %+v", closing)
	}
	closing, _ = show(now.Add(time.Second), server.ShutdownRunning)
	if closing[0].state != shutdownStepActive {
		t.Fatal("presentation marked an operation done before its real result")
	}
	resultAt := now.Add(2 * time.Second)
	closing, done = show(resultAt, server.ShutdownStorageClosed)
	if done || len(closing) != 1 || closing[0].state != shutdownStepDone {
		t.Fatalf("the completed result should stay on its original row: %+v", closing)
	}
	closing, done = show(resultAt.Add(shutdownStepDonePause), server.ShutdownStorageClosed)
	if done || len(closing) != 2 || closing[0].state != shutdownStepDone || closing[1].state != shutdownStepActive {
		t.Fatalf("a fast teardown jumped past the next step: %+v", closing)
	}
}

func TestShutdownUserCountScalesWithinOneAndThreeSlots(t *testing.T) {
	screen := simulationScreen(t, 120, 32)
	now := time.Unix(1700000042, 0)
	for _, tc := range []struct {
		count int
		want  time.Duration
	}{{0, shutdownPaneTime}, {6, shutdownPaneFold + 7*shutdownItemStep}, {200, 3 * shutdownPaneTime}} {
		d := dashboard{users: make(map[string]server.LiveUser)}
		for i := range tc.count {
			id := fmt.Sprintf("user-%03d", i)
			d.users[id] = server.LiveUser{ActivityUser: server.ActivityUser{ID: id, Name: id}}
		}
		var frame shutdownFrame
		frame.capture(screen, &d, now)
		users := frame.panes[0]
		if users.end != tc.want {
			t.Errorf("%d users: pane duration = %v; want %v", tc.count, users.end, tc.want)
		}
		if tc.count == 200 && len(users.items) <= int(users.closeAt/shutdownItemStep) {
			t.Fatal("test requires enough visible users to share a frame")
		}
	}
}

func TestShutdownStepMarksOriginalLineDoneBeforeShowingNext(t *testing.T) {
	screen := simulationScreen(t, 80, 24)
	const firstRow = (24-shutdownCardHeight)/2 + 3
	for _, tc := range []struct {
		lang                i18n.Lang
		first, second, done string
	}{
		{i18n.ZH, "正在保存用户数据", "关闭 HTTP 监听", "完成"},
		{i18n.EN, "Saving user data", "Close HTTP listener", "DONE"},
	} {
		active := []shutdownStep{{label: tc.first}}
		drawShutdownProgress(screen, 20, active, 0, false, tc.lang)
		screen.Show()
		rows := strings.Split(strings.TrimPrefix(screenText(screen), "\n"), "\n")
		if line := rows[firstRow]; strings.TrimSpace(line) != tc.first+"..." {
			t.Fatalf("active step: %q", line)
		}
		active[0].state = shutdownStepDone
		active = append(active, shutdownStep{label: tc.second})
		drawShutdownProgress(screen, 30, active, 0, false, tc.lang)
		screen.Show()
		rows = strings.Split(strings.TrimPrefix(screenText(screen), "\n"), "\n")
		if line := rows[firstRow]; strings.TrimSpace(line) != tc.first+" "+tc.done {
			t.Fatalf("completed step did not change in place: %q", line)
		}
		if line := rows[firstRow+1]; strings.TrimSpace(line) != tc.second+"..." {
			t.Fatalf("next step did not advance to a new row: %q", line)
		}
		_, style, _ := screen.Get((80-58)/2+2+uniseg.StringWidth(tc.first)+1, firstRow)
		if fg, _, _ := style.Decompose(); fg != tcell.ColorLightGreen {
			t.Fatalf("completed status should be green, got %v", fg)
		}
	}
}

func TestShutdownProgressShowsMoreRecentSteps(t *testing.T) {
	screen := simulationScreen(t, 80, 24)
	var steps []shutdownStep
	for i := range 9 {
		steps = append(steps, shutdownStep{label: fmt.Sprintf("step %d", i), state: shutdownStepDone})
	}
	drawShutdownProgress(screen, 100, steps, 0, false, i18n.EN)
	screen.Show()
	if text := screenText(screen); !strings.Contains(text, "step 0 DONE") || !strings.Contains(text, "step 8 DONE") {
		t.Fatalf("expected nine visible steps: %s", text)
	}
}

func TestDashboardSubmenuKeepsItsParentVisible(t *testing.T) {
	screen := simulationScreen(t, 80, 24)
	now := time.Now()
	d := dashboard{still: true}
	parent := openDashboardMenu(now, &d, false, menuNone)
	parent.selected = 3
	if action := parent.handle(screen, tcell.KeyRight, now); action != menuFilters {
		t.Fatal("right should open the selected submenu")
	}
	child := openDashboardMenu(now, &d, false, menuFilters)
	child.parent = &parent
	d.paint(screen, now)
	child.draw(screen, now)
	text := screenText(screen)
	for _, label := range []string{"筛选日志", "查看连接", "展开系统日志", "全部日志"} {
		if !strings.Contains(text, label) {
			t.Fatalf("both menu levels should be visible, missing %q", label)
		}
	}
	if action := child.handle(screen, tcell.KeyRight, now); action != menuNone {
		t.Fatal("right should neither confirm a leaf nor open a third level")
	}
	if action := child.handle(screen, tcell.KeyLeft, now); action != menuParent || parent.selected != 3 {
		t.Fatal("left should restore the original parent selection")
	}
}

func TestQuitDialogOpensWithTwoLines(t *testing.T) {
	const width, height = 80, 24
	screen := simulationScreen(t, width, height)
	drawQuitDialog(screen, quitCancel, visual.DialogOpenDuration/2, -1, i18n.ZH)
	rows := 0
	for y := 0; y < height; y++ {
		if glyph, _, _ := screen.Get(width/2, y); glyph == "─" {
			rows++
		}
	}
	if rows != 2 || strings.Contains(screenText(screen), i18n.ShutdownConfirmTitle.Get(i18n.ZH)) {
		t.Fatal("opening should expose two lines before displaying the dialog")
	}
	screen.Clear()
	drawQuitDialog(screen, quitCancel, visual.DialogOpenDuration, -1, i18n.ZH)
	if !strings.Contains(screenText(screen), i18n.ShutdownConfirmTitle.Get(i18n.ZH)) {
		t.Fatal("the title should be visible after the reveal")
	}
}
