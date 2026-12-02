package live

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"

	"link-chat/pkg/i18n"
	"link-chat/pkg/server"
	"link-chat/pkg/tui/anim"
	"link-chat/pkg/tui/widget"
)

var categoryColor = map[server.ActivityCategory]tcell.Color{
	server.ActivityMessage: tcell.ColorAqua,
	server.ActivitySocial:  tcell.ColorFuchsia,
	server.ActivityAccount: tcell.ColorLightGreen,
	server.ActivitySystem:  tcell.ColorYellow,
}

var (
	dashboardBlack = tcell.NewHexColor(0x000000)
	dashboardBase  = tcell.StyleDefault.Background(dashboardBlack)
	bright         = dashboardBase.Foreground(tcell.ColorWhite)
	muted          = dashboardBase.Foreground(tcell.ColorGray)
	accent         = dashboardBase.Foreground(tcell.ColorAqua)
)

type point struct{ x, y int }

const activityTimeFormat = "15:04:05.000"

var vipUserSweep = anim.Shimmer{Sigma: 1.5, Travel: 1200 * time.Millisecond, Pause: 1500 * time.Millisecond}

func put(screen tcell.Screen, x, y, limit int, style tcell.Style, text string) int {
	if x >= limit {
		return x
	}
	text = clipText(text, limit-x)
	screen.PutStrStyled(x, y, text, style)
	return x + uniseg.StringWidth(text)
}

func drawRule(screen tcell.Screen, x, y, width int, style tcell.Style) {
	if width <= 0 {
		return
	}
	const glyph = "─"
	// Use the same cell widths as tcell. The console locale may make
	// go-runewidth measure these glyphs differently from the renderer.
	cells := uniseg.StringWidth(glyph)
	line := strings.Repeat(glyph, width/cells) + strings.Repeat("-", width%cells)
	screen.PutStrStyled(x, y, line, style)
}

func singleLine(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}

func (d *dashboard) draw(screen tcell.Screen, now time.Time) {
	d.paint(screen, now)
	screen.Show()
}

func (d *dashboard) paint(screen tcell.Screen, now time.Time) []workspacePane {
	w, h := screen.Size()
	screen.Fill(' ', dashboardBase)
	if w < 2 || h < 1 {
		return nil
	}
	title := tr(d.lang, "实况", "Live")
	online, vipOnline, vipTotal := 0, 0, 0
	for _, u := range d.users {
		if u.Online {
			online++
		}
		if d.vipExpiries[u.ID] > now.UnixMilli() {
			vipTotal++
			if u.Online {
				vipOnline++
			}
		}
	}
	vip := fmt.Sprintf(tr(d.lang, "VIP 在线 %d/%d", "VIP Online %d/%d"), vipOnline, vipTotal)
	stats := fmt.Sprintf(tr(d.lang, " v%s  │  在线 %d/%d  │  %s", " v%s  │  Online %d/%d  │  %s"),
		d.stats.Version, online, len(d.users), vip)
	topRight := d.drawDashboardTools(screen, w, now, 3+uniseg.StringWidth(title+stats))
	statusTitle := tr(d.lang, "状态栏", "status bar")
	if d.page != noDetails {
		d.drawDetails(screen, now, topRight, w, h)
		return detailWorkspacePanes(w, h, tr(d.lang, "详情面板", "details panel"), statusTitle)
	}
	if d.systemExpanded {
		put(screen, 1, 0, topRight, accent.Bold(true), tr(d.lang, "系统日志", "System logs"))
		panes := detailWorkspacePanes(w, h, tr(d.lang, "系统日志", "system log"), statusTitle)
		body := paneContent(panes[0].bounds)
		if !body.Empty() {
			d.drawSystemPanel(screen, body.X-1, body.X+body.W, body.Y, body.Y+body.H, body.X+body.W, true)
			drawWorkspaceFrame(screen, panes[0].bounds, workspaceBorder)
		}
		return panes
	}
	x := put(screen, 1, 0, topRight, accent.Bold(true), title)
	uptime := fmt.Sprintf(tr(d.lang, "  │  运行 %s", "  │  Uptime %s"), since(now, d.stats.StartedAt, d.lang))
	if uniseg.StringWidth(stats+uptime) <= topRight-x {
		stats += uptime
	} else if uniseg.StringWidth(stats) > topRight-x {
		stats = fmt.Sprintf(" v%s  │  %s", d.stats.Version, vip)
		if uniseg.StringWidth(stats) > topRight-x {
			stats = "  " + vip
		}
		if uniseg.StringWidth(stats) > topRight-x {
			stats = fmt.Sprintf("  VIP %d/%d", vipOnline, vipTotal)
		}
	}
	if uniseg.StringWidth(stats) <= topRight-x {
		screen.PutStrStyled(x, 0, stats, bright)
	} else {
		put(screen, x, 0, topRight, bright, stats)
	}
	if h < 6 {
		return []workspacePane{{bounds: widget.Rect{W: w, H: 1}, title: statusTitle}}
	}

	layout := dashboardWorkspace(w, h)
	users := paneContent(layout.users)
	channels := paneContent(layout.channels)
	if !users.Empty() {
		put(screen, users.X+1, users.Y, users.X+users.W, accent.Bold(true), tr(d.lang, "用户", "Users"))
		if users.W >= 35 {
			x := put(screen, users.X+8, users.Y, users.X+users.W, dashboardBase.Foreground(tcell.ColorLightGreen), tr(d.lang, "浅绿新登录", "New login"))
			put(screen, x+2, users.Y, users.X+users.W, dashboardBase.Foreground(tcell.ColorGreen), tr(d.lang, "深绿长在线", "Long online"))
		}
	}
	if !channels.Empty() {
		put(screen, channels.X+1, channels.Y, channels.X+channels.W, accent.Bold(true), tr(d.lang, "活跃频道", "Active channels"))
	}
	userRows, more, userItems := d.drawUsers(screen, widget.Rect{X: users.X + 1, Y: users.Y + 1, W: max(0, users.W-2), H: max(0, users.H-1)}, now)
	channelRows, channelItems := d.drawChannels(screen, widget.Rect{X: channels.X, Y: channels.Y + 1, W: channels.W, H: max(0, channels.H-1)}, now)
	if !d.still && !users.Empty() {
		d.drawLinks(screen, now, userRows, channelRows, more, users.X, layout.channels.X-1)
	}
	panes := []workspacePane{
		{bounds: layout.users, items: userItems, title: tr(d.lang, "用户面板", "users panel"), users: true},
		{bounds: layout.channels, items: channelItems, title: tr(d.lang, "频道面板", "channels panel")},
	}
	categories := server.ActivityCategories()
	for i, bounds := range layout.activity {
		category := categories[i]
		d.drawActivityPanel(screen, bounds, category)
		title := fmt.Sprintf(tr(d.lang, "%s日志", "%s log"), categoryName(d.lang, category))
		panes = append(panes, workspacePane{bounds: bounds, title: title})
	}
	for _, pane := range panes {
		drawWorkspaceFrame(screen, pane.bounds, workspaceBorder)
	}
	return append(panes, workspacePane{bounds: widget.Rect{W: w, H: 1}, title: statusTitle})
}

// The clock has a fixed place even when the status text needs to be clipped.
func (d *dashboard) drawDashboardTools(screen tcell.Screen, width int, now time.Time, minTitle int) int {
	clock := now.Format("15:04:05")
	if width < len(clock) {
		return width
	}
	clockX := max(0, width-len(clock)-1)
	screen.PutStrStyled(clockX, 0, clock, accent.Bold(true))
	right := max(0, clockX-2)

	menu := tr(d.lang, "F1 菜单", "F1 Menu")
	hint := menu + tr(d.lang, "  Esc 退出", "  Esc Quit")
	if d.page != noDetails {
		hint = menu + tr(d.lang, "  Esc 返回", "  Esc Back")
		minTitle = 15
	} else if d.systemExpanded {
		hint = tr(d.lang, "S 返回  ", "S Back  ") + hint
		minTitle = 9
	}
	if d.frozen {
		paused := tr(d.lang, "已暂停", "Paused")
		hint, menu = paused+"  "+hint, paused+"  "+menu
		minTitle = min(minTitle, 12)
	}
	for _, keys := range []string{hint, menu} {
		start := right - uniseg.StringWidth(keys)
		if start >= minTitle {
			screen.PutStrStyled(start, 0, keys, muted)
			return start - 2
		}
	}
	return right
}

func drawVIPName(screen tcell.Screen, at point, limit int, user server.LiveUser, style tcell.Style, now time.Time) {
	name := clipText(user.Name, limit-at.x)
	width := uniseg.StringWidth(name)
	age := time.Duration(now.UnixMilli()%vipUserSweep.Cycle().Milliseconds())*time.Millisecond +
		time.Duration(at.x*19+at.y*61)*time.Millisecond
	paletteBase, _, _ := style.Decompose()
	base := tcell.NewRGBColor(paletteBase.RGB())
	highlight := tcell.NewHexColor(0xe0e0e0)
	limited := tcell.ColorSilver
	colors := screen.Colors()
	if user.Online {
		// Login greens are already pale. Give the moving highlight its own
		// brightness range, and use distinct palette slots on Windows Console.
		r, g, b := base.RGB()
		base = tcell.NewRGBColor(r*3/5, max(128, g*2/3+22), b*3/5)
		highlight = tcell.NewHexColor(0xc0ffd0)
		limited = tcell.ColorLime
		if colors <= 16 {
			style = style.Foreground(tcell.ColorGreen)
		}
	}
	glyphs := uniseg.NewGraphemes(name)
	for cell := 0; glyphs.Next(); cell += glyphs.Width() {
		b := vipUserSweep.Brightness(cell, width, age)
		glyphStyle := style
		switch {
		case colors <= 8:
			glyphStyle = style.Bold(b >= 0.6)
		case colors <= 16:
			if b >= 0.6 {
				glyphStyle = style.Foreground(limited).Bold(true)
			}
		case colors < 1<<24:
			glyphStyle = style.Foreground(anim.ShimmerColor(base, highlight, b, anim.Depth256))
		default:
			glyphStyle = style.Foreground(anim.ShimmerColor(base, highlight, b, anim.DepthTrue))
		}
		screen.PutStrStyled(at.x+cell, at.y, glyphs.Str(), glyphStyle)
	}
}

func userStyle(user server.LiveUser, now time.Time) tcell.Style {
	if !user.Online {
		return muted
	}
	age := now.Sub(time.UnixMilli(user.OnlineSince))
	color := tcell.ColorPaleGreen
	switch {
	case age >= time.Hour:
		color = tcell.ColorGreen
	case age >= 10*time.Minute:
		color = tcell.ColorSpringGreen
	case age >= time.Minute:
		color = tcell.ColorLightGreen
	}
	return dashboardBase.Foreground(color)
}

func (d *dashboard) drawChannels(screen tcell.Screen, area widget.Rect, now time.Time) (map[string]point, []widget.Rect) {
	type item struct {
		id string
		channelBox
	}
	var channels []item
	rows := make(map[string]point)
	limit := area.H / 3
	if area.W < 8 || limit == 0 {
		return rows, nil
	}
	order := func(a, b item) int {
		if a.at.Equal(b.at) {
			return strings.Compare(a.id, b.id)
		}
		return b.at.Compare(a.at)
	}
	for id, ch := range d.channels {
		if now.Sub(ch.at) < channelTTL {
			next := item{id, ch}
			if len(channels) == limit && order(next, channels[limit-1]) >= 0 {
				continue
			}
			index, _ := slices.BinarySearchFunc(channels, next, order)
			channels = slices.Insert(channels, index, next)
			channels = channels[:min(len(channels), limit)]
		}
	}
	var boxes []widget.Rect
	for i, ch := range channels {
		style := accent
		switch age := now.Sub(ch.at); {
		case age >= 7*time.Second:
			style = muted
		case age >= 5*time.Second:
			style = dashboardBase.Foreground(tcell.ColorTeal)
		}
		box := widget.Rect{X: area.X + 1, Y: area.Y + i*3, W: area.W - 1, H: 3}
		drawWorkspaceFrame(screen, box, style)
		body := paneContent(box)
		put(screen, body.X, body.Y, body.X+body.W, style, "#"+ch.name)
		rows[ch.id] = point{area.X, body.Y}
		boxes = append(boxes, box)
	}
	return rows, boxes
}

func (d *dashboard) drawLinks(screen tcell.Screen, now time.Time, users, channels map[string]point, more *point, userGutter, channelGutter int) {
	d.links = slices.DeleteFunc(d.links, func(link linkAnimation) bool { return now.Sub(link.at) >= linkDuration })
	for _, link := range d.links {
		from, shown := users[link.from]
		if !shown {
			if more == nil {
				continue
			}
			from = *more
		}
		to, shown := users[link.to]
		if link.channel != "" {
			to, shown = channels[link.channel]
		}
		if !shown {
			if more == nil || link.channel != "" {
				continue
			}
			to = *more
		}
		elbow := userGutter
		if link.channel != "" {
			elbow = channelGutter
		}
		link.draw(screen, now, linkPath(from, to, elbow))
	}
}

func linkPath(from, to point, elbow int) []point {
	path := []point{from}
	current := from
	if from.y != to.y {
		for current.x != elbow {
			current.x = stepToward(current.x, elbow)
			path = append(path, current)
		}
		for current.y != to.y {
			current.y = stepToward(current.y, to.y)
			path = append(path, current)
		}
	}
	for current.x != to.x {
		current.x = stepToward(current.x, to.x)
		path = append(path, current)
	}
	return path
}

func stepToward(from, to int) int {
	if to < from {
		return from - 1
	}
	return from + 1
}

func (link linkAnimation) draw(screen tcell.Screen, now time.Time, path []point) {
	progress := float64(now.Sub(link.at)) / float64(linkDuration)
	grow := min(1, max(0, progress/0.45))
	retract := min(1, max(0, (progress-0.57)/0.43))
	head := 1 + int(math.Round(grow*float64(len(path)-1)))
	tail := int(math.Floor(retract * float64(len(path))))
	arrived := head == len(path)
	path = path[min(tail, head):head]
	for i, p := range path {
		if glyph, _, _ := screen.Get(p.x, p.y); glyph != "" && glyph != " " {
			continue
		}
		mask := 0
		if i > 0 {
			mask |= direction(p, path[i-1])
		} else if tail == 0 {
			mask |= north
		}
		if i+1 < len(path) {
			mask |= direction(p, path[i+1])
		} else if arrived {
			if link.channel == "" {
				mask |= north
			} else {
				mask |= east
			}
		}
		screen.PutStrStyled(p.x, p.y, lineGlyphs[mask], link.style)
	}
}

const (
	north = 1 << iota
	east
	south
	west
)

var lineGlyphs = [16]string{
	0: "·", north: "╵", east: "╶", south: "╷", west: "╴",
	north | south: "│", east | west: "─",
	south | east: "┌", south | west: "┐", north | east: "└", north | west: "┘",
}

func direction(from, to point) int {
	switch {
	case to.y < from.y:
		return north
	case to.y > from.y:
		return south
	case to.x > from.x:
		return east
	default:
		return west
	}
}

func (d *dashboard) drawActivityPanel(screen tcell.Screen, bounds widget.Rect, category server.ActivityCategory) {
	body := paneContent(bounds)
	if body.Empty() {
		return
	}
	end := body.X + body.W
	if category == server.ActivitySystem {
		d.drawSystemPanel(screen, body.X-1, end, body.Y, body.Y+body.H, end, false)
		return
	}
	panel := d.panels[category]
	style := dashboardBase.Foreground(categoryColor[category]).Bold(true)
	put(screen, body.X, body.Y, end, style, fmt.Sprintf("%s %d", categoryName(d.lang, category), panel.Total))
	for row := 0; row < min(body.H-1, len(panel.Recent)); row++ {
		entry := panel.Recent[len(panel.Recent)-1-row]
		text := entry.Summary
		if body.W >= 28 {
			text = time.UnixMilli(entry.At).Format(activityTimeFormat) + " " + text
		}
		put(screen, body.X, body.Y+1+row, end, bright, text)
	}
}
func panelBounds(width, i int) (left, right int) {
	sharedWidth := width * 3 / 4
	if width >= 72 {
		sharedWidth = width * 2 / 3
	}
	if i == 3 {
		return sharedWidth, width
	}
	return i * sharedWidth / 3, (i + 1) * sharedWidth / 3
}

func (d *dashboard) drawSystemPanel(screen tcell.Screen, left, right, top, bottom, titleRight int, expanded bool) {
	panel := d.panels[server.ActivitySystem]
	panel.Total += d.technical.Total
	system, technical := panel.Recent, d.technical.Recent
	if expanded {
		if len(d.systemLogs.entries) > 0 {
			system = d.systemLogs.snapshot()
		}
		if len(d.technicalLogs) > 0 {
			technical = d.technicalLogs
		}
	}
	panel.Recent = append(slices.Clone(system), technical...)
	slices.Reverse(panel.Recent)
	slices.SortStableFunc(panel.Recent, func(a, b server.ActivityEntry) int {
		return time.UnixMilli(b.At).Compare(time.UnixMilli(a.At))
	})
	style := dashboardBase.Foreground(categoryColor[server.ActivitySystem]).Bold(true)
	x := put(screen, left+1, top, titleRight, style, fmt.Sprintf("%s %d", categoryName(d.lang, server.ActivitySystem), panel.Total))
	if !expanded {
		hint := tr(d.lang, "S 展开", "S Expand")
		put(screen, max(x+2, right-runewidth.StringWidth(hint)-1), top, right, muted, hint)
	}

	columns := right - left - 1
	if columns < 2 {
		return
	}
	if expanded {
		d.drawSystemHistory(screen, left+1, right, top+1, bottom, panel.Recent)
		return
	}
	y := top + 1
	for i, entry := range panel.Recent[:min(len(panel.Recent), server.ActivityPreviewLimit)] {
		if y == bottom {
			break
		}
		text := singleLine(entry.Summary)
		room := bottom - y
		if i+1 < len(panel.Recent) {
			room = min(room, 3)
		}
		for _, line := range wrapSystemEntry(text, columns, room) {
			put(screen, left+1, y, right, bright, line)
			y++
		}
	}
}

func (d *dashboard) drawSystemHistory(screen tcell.Screen, left, right, top, bottom int, entries []server.ActivityEntry) {
	var lines []string
	for _, entry := range entries {
		text := time.UnixMilli(entry.At).Format(activityTimeFormat) + " " + singleLine(entry.Summary)
		lines = append(lines, wrapSystemEntry(text, right-left, len(text))...)
	}
	if len(lines) == 0 {
		if top < bottom {
			put(screen, left, top, right, muted, tr(d.lang, "暂无记录", "No entries"))
		}
		return
	}
	room := bottom - top
	if room < 1 {
		return
	}
	if room > 1 {
		room--
	}
	d.detailOffset = min(d.detailOffset, max(0, len(lines)-room))
	end := min(len(lines), d.detailOffset+room)
	for i, line := range lines[d.detailOffset:end] {
		put(screen, left, top+i, right, bright, line)
	}
	if top+room < bottom {
		hint := tr(d.lang, "↑↓ 滚动 · PgUp/PgDn 翻页", "↑↓ Scroll · PgUp/PgDn Page")
		put(screen, left, bottom-1, right, muted, fmt.Sprintf("%d–%d/%d  %s", d.detailOffset+1, end, len(lines), hint))
	}
}

func wrapSystemEntry(text string, width, rows int) []string {
	var lines []string
	for len(lines) < rows && text != "" {
		if len(lines)+1 == rows {
			return append(lines, runewidth.Truncate(text, width, "…"))
		}
		line := runewidth.Truncate(text, width, "")
		if len(line) == len(text) {
			return append(lines, line)
		}
		// Prefer a word boundary for diagnostic fields, but use the full
		// width for Chinese text and long unbroken values such as paths.
		if cut := strings.LastIndexByte(line, ' '); cut > 0 && runewidth.StringWidth(line[:cut]) >= width/2 {
			line = line[:cut]
		}
		lines = append(lines, line)
		text = strings.TrimSpace(text[len(line):])
	}
	return lines
}

func since(now time.Time, at int64, lang i18n.Lang) string {
	if at == 0 {
		return "—"
	}
	d := max(0, now.Sub(time.UnixMilli(at)))
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf(tr(lang, "%d天", "%dd"), d/(24*time.Hour))
	case d >= time.Hour:
		return fmt.Sprintf(tr(lang, "%d小时", "%dh"), d/time.Hour)
	case d >= time.Minute:
		return fmt.Sprintf(tr(lang, "%d分", "%dm"), d/time.Minute)
	default:
		return fmt.Sprintf(tr(lang, "%d秒", "%ds"), d/time.Second)
	}
}
