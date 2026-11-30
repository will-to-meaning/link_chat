package live

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"

	"link-chat/pkg/i18n"
	"link-chat/pkg/server"
	"link-chat/pkg/tui/widget"
)

func TestWorkspaceFramesFitInBothConsoleWidths(t *testing.T) {
	previousTextWidth := runewidth.DefaultCondition.EastAsianWidth
	previousScreenWidth := uniseg.EastAsianAmbiguousWidth
	t.Cleanup(func() {
		runewidth.DefaultCondition.EastAsianWidth = previousTextWidth
		uniseg.EastAsianAmbiguousWidth = previousScreenWidth
	})
	runewidth.DefaultCondition.EastAsianWidth = true
	const height = 24
	for _, glyphWidth := range []int{1, 2} {
		uniseg.EastAsianAmbiguousWidth = glyphWidth
		for _, width := range []int{45, 80, 81} {
			t.Run(fmt.Sprintf("glyphWidth=%d/screenWidth=%d", glyphWidth, width), func(t *testing.T) {
				screen := simulationScreen(t, width, height)
				now := time.Now()
				d := dashboard{channels: map[string]channelBox{"room": {name: "test_39-room", at: now}}}
				panes := d.paint(screen, now)
				check := func(box widget.Rect) {
					t.Helper()
					left, right := box.X, box.X+box.W-uniseg.StringWidth("╮")
					for _, corner := range []struct {
						x, y  int
						glyph rune
					}{
						{left, box.Y, '╭'}, {right, box.Y, '╮'}, {left, box.Y + box.H - 1, '╰'}, {right, box.Y + box.H - 1, '╯'},
					} {
						r, _, _, cells := screen.GetContent(corner.x, corner.y)
						if r != corner.glyph || corner.x+cells > box.X+box.W {
							t.Fatalf("corner (%d,%d)=%q width=%d, want %q", corner.x, corner.y, r, cells, corner.glyph)
						}
					}
				}
				for _, pane := range panes {
					if pane.bounds.H >= 3 {
						check(pane.bounds)
					}
					for _, item := range pane.items {
						if item.H >= 3 {
							check(item)
						}
					}
				}
				body := screenTextAfterShow(screen)
				if !strings.Contains(body, "#test_") || strings.Contains(body, "─…") {
					t.Fatalf("bad frame: %s", body)
				}
			})
		}
	}
}

func screenTextAfterShow(screen tcell.SimulationScreen) string {
	screen.Show()
	return screenText(screen)
}
func TestDashboardTopClockHasSecondPrecision(t *testing.T) {
	screen := simulationScreen(t, 50, 15)
	d := dashboard{}
	now := time.Date(2026, 11, 27, 17, 25, 8, 0, time.Local)
	for _, expanded := range []bool{false, true} {
		d.systemExpanded = expanded
		for _, elapsed := range []time.Duration{0, time.Second} {
			timestamp := now.Add(elapsed)
			d.draw(screen, timestamp)
			top := strings.Split(screenText(screen), "\n")[1]
			if want := timestamp.Format("15:04:05"); !strings.HasSuffix(strings.TrimSpace(top), want) {
				t.Fatalf("expanded=%t top row = %q, want clock %q", expanded, top, want)
			}
		}
	}
}

func TestDashboardVIPCountAndShimmer(t *testing.T) {
	now := time.UnixMilli(2700 * 1000000)
	d := dashboard{
		lang:  i18n.EN,
		stats: server.LiveStats{Version: "7.0.0", StartedAt: now.UnixMilli()},
		users: map[string]server.LiveUser{
			"online":  {ActivityUser: server.ActivityUser{ID: "online", Name: "OnlineVIP"}, Online: true},
			"offline": {ActivityUser: server.ActivityUser{ID: "offline", Name: "OfflineVIP"}},
			"expired": {ActivityUser: server.ActivityUser{ID: "expired", Name: "Expired"}, Online: true},
		},
		vipExpiries: map[string]int64{"online": now.Add(time.Hour).UnixMilli(),
			"offline": now.Add(time.Minute).UnixMilli(), "expired": now.UnixMilli()},
	}
	for _, width := range []int{44, 100} {
		screen := simulationScreen(t, width, 16)
		d.draw(screen, now)
		top := strings.Split(screenText(screen), "\n")[1]
		if !strings.Contains(top, "VIP Online 1/2") || !strings.HasSuffix(strings.TrimSpace(top), now.Format("15:04:05")) {
			t.Fatalf("width %d: missing VIP count or clock in %q", width, top)
		}
	}
	screen := simulationScreen(t, 100, 16)
	area := widget.Rect{W: 100, H: 12}
	rows, _, _ := d.drawUsers(screen, area, now)
	for _, id := range []string{"online", "offline", "expired"} {
		p := rows[id]
		// Put the band over the second cell after applying the same spacing offset as the row.
		age := 400*time.Millisecond - time.Duration(p.x*19+(p.y-1)*61)*time.Millisecond
		d.drawUsers(screen, area, now.Add(vipUserSweep.Cycle()+age))
		_, _, style, _ := screen.GetContent(p.x+1, p.y-1)
		fg, _, _ := style.Decompose()
		r, g, b := fg.RGB()
		switch id {
		case "online":
			if g <= r || g <= b || fg == tcell.ColorGreen {
				t.Fatalf("online shimmer should brighten green: %v", fg)
			}
		case "offline":
			if r != g || g != b || fg == tcell.ColorGray {
				t.Fatalf("offline shimmer should brighten gray: %v", fg)
			}
		case "expired":
			if fg != tcell.ColorGreen {
				t.Fatalf("expired VIP should use the standard online style: %v", fg)
			}
		}
	}
}

type fixedColorScreen struct {
	tcell.Screen
	colors int
}

func (s fixedColorScreen) Colors() int { return s.colors }

func TestOnlineVIPShimmerHasContrastAtEachLoginAge(t *testing.T) {
	start := time.UnixMilli(2700 * 1000000)
	at := point{1, 1}
	screen := simulationScreen(t, 30, 8)
	const phaseOffset = (19 + 61) * time.Millisecond
	for _, colors := range []int{16, 256, 1 << 24} {
		for _, onlineFor := range []time.Duration{3 * time.Second, 2 * time.Minute, 15 * time.Minute, time.Hour} {
			device := fixedColorScreen{Screen: screen, colors: colors}
			user := server.LiveUser{
				ActivityUser: server.ActivityUser{Name: "greenvip"},
				Online:       true, OnlineSince: start.Add(-onlineFor).UnixMilli(),
			}
			capture := func(phase time.Duration) tcell.Color {
				now := start.Add(phase - phaseOffset)
				drawVIPName(device, at, 30, user, userStyle(user, now), now)
				_, _, style, _ := screen.GetContent(at.x+3, at.y)
				fg, _, _ := style.Decompose()
				return fg
			}
			rest, peak := capture(1700*time.Millisecond), capture(530*time.Millisecond)
			if colors == 16 {
				if rest != tcell.ColorGreen || peak != tcell.ColorLime {
					t.Fatalf("16 colors, online for %v: rest %v, peak %v", onlineFor, rest, peak)
				}
				continue
			}
			r, g, b := peak.RGB()
			_, quietGreen, _ := rest.RGB()
			if g <= r || g <= b || g-quietGreen < 50 {
				t.Fatalf("%d colors, online for %v: green contrast too low, rest %v, peak %v", colors, onlineFor, rest, peak)
			}
		}
	}
}

func TestPausedDashboardKeepsEventsAndAnimationsFrozen(t *testing.T) {
	now := time.Now()
	d := dashboard{
		users:    map[string]server.LiveUser{"u1": {ActivityUser: server.ActivityUser{ID: "u1", Name: "Alice"}}},
		channels: map[string]channelBox{"c1": {name: "lobby", at: now}},
		panels:   make(map[server.ActivityCategory]server.ActivityPanel),
	}
	for range server.ActivityPreviewLimit {
		d.panels[server.ActivitySystem] = d.panels[server.ActivitySystem].Add(server.ActivityEntry{Summary: "before"})
	}
	paused := d.freeze()
	d.apply(server.Activity{Category: server.ActivitySystem, Summary: "after", Kind: "online", Actor: d.users["u1"].ActivityUser})
	d.still = true
	d.animate(server.Activity{Kind: "message", Channel: &server.LiveChannel{ID: "c2", Name: "staff"}}, now)
	if got := paused.panels[server.ActivitySystem].Recent[0].Summary; got != "before" ||
		paused.users["u1"].Online || len(paused.channels) != 1 {
		t.Fatalf("paused dashboard changed: %+v", paused)
	}
	if !d.users["u1"].Online || len(d.channels) != 2 || len(d.links) != 0 {
		t.Fatalf("event tracking should continue with animation disabled: %+v", d)
	}
}

func TestLogFilterKeepsWarningsAcrossOrdinaryLogTraffic(t *testing.T) {
	logs := NewLogSink()
	fmt.Fprintln(logs, "14:05:00 WRN queued work")
	fmt.Fprintln(logs, "14:05:00 ERR failed work")
	for range server.ActivityPreviewLimit + 1 {
		fmt.Fprintln(logs, "14:05:01 INF healthy")
	}
	d := dashboard{page: logDetails, filter: menuLogWarnings}
	logs.update(&d)
	title, rows := d.detailRows(time.Now())
	if title != "警告和错误" || len(rows) != 2 || !strings.Contains(rows[0], "failed work") || !strings.Contains(rows[1], "queued work") {
		t.Fatalf("warning filter = %q, %v", title, rows)
	}
}

func TestExpandedLogHistoryKeepsNewestEntriesInOrder(t *testing.T) {
	logs := NewLogSink()
	for i := range systemLogLimit + 15 {
		fmt.Fprintf(logs, "INF diagnostic %d\n", i)
	}
	d := dashboard{}
	logs.update(&d)
	entries := d.technicalLogs
	if len(entries) != systemLogLimit || entries[0].Summary != "INF diagnostic 15" ||
		entries[len(entries)-1].Summary != fmt.Sprintf("INF diagnostic %d", systemLogLimit+14) {
		t.Fatalf("incorrect history size or order: %d entries", len(entries))
	}
	if len(d.technical.Recent) != server.ActivityPreviewLimit {
		t.Fatal("the compact panel's preview limit changed")
	}
}

func TestDashboardDetailsShowConnectionAndRecentChannelData(t *testing.T) {
	now := time.Now()
	d := dashboard{
		page:          connectionDetails,
		users:         map[string]server.LiveUser{"u1": {ActivityUser: server.ActivityUser{Name: "Alice"}}},
		connections:   []server.OnlineConn{{UserID: "u1", Device: "desktop", ClientVersion: "6.1.0", Since: now.Add(-time.Minute).UnixMilli()}},
		channels:      map[string]channelBox{"c1": {"lobby", now}, "c2": {"old", now.Add(-channelActivityWindow)}},
		channelCounts: map[string]server.LiveChannel{"c1": {OnlineCount: 2, MemberCount: 3}},
	}
	_, rows := d.detailRows(now)
	if len(rows) != 1 || !strings.Contains(rows[0], "Alice") || !strings.Contains(rows[0], "desktop") || !strings.Contains(rows[0], "6.1.0") {
		t.Fatalf("connection details = %v", rows)
	}
	d.page = channelDetails
	_, rows = d.detailRows(now)
	if len(rows) != 1 || !strings.Contains(rows[0], "#lobby") || !strings.Contains(rows[0], "2/3") {
		t.Fatalf("active channel details = %v", rows)
	}
}

func TestDashboardScatterAndOverflow(t *testing.T) {
	screen := simulationScreen(t, 80, 14)
	now := time.Now()
	d := dashboard{users: make(map[string]server.LiveUser)}
	for i := range 30 {
		id := fmt.Sprintf("user%02d", i)
		d.users[id] = server.LiveUser{ActivityUser: server.ActivityUser{ID: id, Name: id}}
	}
	for _, user := range []server.LiveUser{
		{ActivityUser: server.ActivityUser{ID: "carol", Name: "carol"}},
		{ActivityUser: server.ActivityUser{ID: "bob", Name: "bob"}, Online: true, OnlineSince: now.Add(-time.Hour).UnixMilli()},
		{ActivityUser: server.ActivityUser{ID: "alice", Name: "alice"}, Online: true, OnlineSince: now.UnixMilli()},
	} {
		d.users[user.ID] = user
	}
	area := widget.Rect{X: 1, Y: 3, W: 62, H: 8}
	rows, overflow, items := d.drawUsers(screen, area, now)
	screen.Show()
	if overflow == nil {
		t.Fatal("missing overflow anchor")
	}
	if marker := fmt.Sprintf("还有 %d 人", len(d.users)-len(rows)); !strings.Contains(screenText(screen), marker) {
		t.Fatalf("missing %q in %s", marker, screenText(screen))
	}
	for _, expected := range []struct {
		id    string
		color tcell.Color
	}{{"alice", tcell.ColorPaleGreen}, {"bob", tcell.ColorGreen}, {"carol", tcell.ColorGray}} {
		location, visible := rows[expected.id]
		if !visible {
			t.Fatalf("%s missing from first row", expected.id)
		}
		letter, _, style, _ := screen.GetContent(location.x, location.y-1)
		fg, _, _ := style.Decompose()
		if letter != rune(expected.id[0]) || fg != expected.color {
			t.Fatalf("%s: initial %q, color %v", expected.id, letter, fg)
		}
	}
	for i, item := range items {
		for _, next := range items[i+1:] {
			if item.Y == next.Y && item.X < next.X+next.W && next.X < item.X+item.W {
				t.Fatalf("scattered names overlap: %+v and %+v", item, next)
			}
		}
	}
	again, _, _ := d.drawUsers(screen, area, now.Add(time.Second))
	if !maps.Equal(rows, again) {
		t.Fatal("the layout moved when only time advanced")
	}
	d.scatterSeed, d.scatter = 42, nil
	different, _, _ := d.drawUsers(screen, area, now)
	if maps.Equal(rows, different) {
		t.Fatal("different layout seeds produced the same placement")
	}
}

func TestDashboardFourPanelsWrapSystemMessages(t *testing.T) {
	now := time.Now()
	d := dashboard{panels: make(map[server.ActivityCategory]server.ActivityPanel)}
	for _, category := range server.ActivityCategories() {
		for i := range 12 {
			entry := server.ActivityEntry{At: now.Add(-time.Duration(14-i) * time.Second).UnixMilli(), Summary: fmt.Sprintf("activity %02d", i)}
			d.panels[category] = d.panels[category].Add(entry)
		}
	}
	logs := NewLogSink()
	const long = "WRN storage error err=SQLite busy while reading D:/very/long/server/data/database.sqlite END-OF-DIAGNOSTIC"
	for i := range 8 {
		fmt.Fprintf(logs, "11:20:00 INF system event %d\n", i)
	}
	fmt.Fprintln(logs, long)
	d.technical = logs.snapshot()
	if len(d.technical.Recent) != server.ActivityPreviewLimit || d.technical.Total != 9 {
		t.Fatalf("technical log snapshot: %+v", d.technical)
	}

	screen := simulationScreen(t, 80, 24)
	d.draw(screen, now)
	body := screenText(screen)
	for _, want := range []string{"消息 12", "社交 12", "账号 12", "系统 21", "S 展开", "WRN storage error", "…"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in %s", want, body)
		}
	}
	if strings.Contains(body, "activity 00") {
		t.Fatal("old activity outside the preview window")
	}

	d.systemExpanded = true
	expanded := simulationScreen(t, 50, 14)
	d.draw(expanded, now)
	if body := screenText(expanded); !strings.Contains(body, "S 返回") || !strings.Contains(body, "END-OF-DIAGNOSTIC") {
		t.Fatalf("expanded system log: %s", body)
	}
	for _, line := range wrapSystemEntry("封禁已解除 alice bob carol 确认完成", 12, 6) {
		if runewidth.StringWidth(line) > 12 || strings.HasSuffix(line, "…") {
			t.Fatalf("incorrect wrapping with wide characters: %q", line)
		}
	}
}

func TestDashboardLinkGrowsAndRetractsFromSender(t *testing.T) {
	screen := simulationScreen(t, 50, 14)
	now := time.Now()
	link := linkAnimation{at: now, style: accent}
	from, to := point{1, 4}, point{16, 6}
	path := linkPath(from, to, 0)
	if path[0] != from || path[len(path)-1] != to {
		t.Fatalf("wrong endpoints: %v", path)
	}
	for _, phase := range []struct {
		progress float64
		from, to bool
	}{{0.10, true, false}, {0.50, true, true}, {0.85, false, true}, {1.0, false, false}} {
		screen.Clear()
		link.draw(screen, now.Add(time.Duration(phase.progress*float64(linkDuration))), path)
		start, _, _, _ := screen.GetContent(from.x, from.y)
		end, _, _, _ := screen.GetContent(to.x, to.y)
		if (start != ' ') != phase.from || (end != ' ') != phase.to {
			t.Fatalf("phase %.2f: sender=%q recipient=%q", phase.progress, start, end)
		}
	}
}

func simulationScreen(t *testing.T, width, height int) tcell.SimulationScreen {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(width, height)
	return screen
}

func screenText(screen tcell.SimulationScreen) string {
	width, height := screen.Size()
	var text strings.Builder
	for y := range height {
		text.WriteByte('\n')
		for x := 0; x < width; {
			glyph, _, cells := screen.Get(x, y)
			text.WriteString(glyph)
			x += max(1, cells)
		}
	}
	return text.String()
}
