package live

import (
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
	visual "github.com/will-to-meaning/terminal_visuals"

	"link-chat/pkg/server"
	"link-chat/pkg/tui/layout"
)

type dashboardMenu struct {
	open, still bool
	level       menuAction
	changed     time.Time
	selected    int
	parent      *dashboardMenu
	wrap        visual.FanWrap
	focusAt     time.Time
	labels      []string
	actions     []menuAction
}

type menuAction int

const (
	menuNone menuAction = iota
	menuQuit
	menuSystemLogs
	menuPause
	menuFilters
	menuConnections
	menuChannels
	menuMotion
	menuLanguage
	menuSimulation
	menuSimulationEnable
	menuSimulationDisable
	menuOpenAdmin
	menuOpenSimulation
	menuParent
	menuLogAll
	menuLogMessage
	menuLogSocial
	menuLogAccount
	menuLogSystem
	menuLogWarnings
)

func openDashboardMenu(now time.Time, d *dashboard, paused bool, level menuAction) dashboardMenu {
	m := dashboardMenu{open: true, level: level, still: d.still, changed: now, focusAt: now}
	l := d.lang
	switch level {
	case menuFilters:
		m.labels = []string{tr(l, "全部日志", "All logs")}
		for _, category := range server.ActivityCategories() {
			m.labels = append(m.labels, categoryName(l, category))
		}
		m.labels = append(m.labels, tr(l, "警告和错误", "Warnings and errors"))
		m.actions = []menuAction{menuLogAll, menuLogMessage, menuLogSocial, menuLogAccount, menuLogSystem, menuLogWarnings}
		return m
	case menuSimulation:
		m.labels = []string{tr(l, "开启", "Enable"), tr(l, "关闭", "Disable")}
		m.actions = []menuAction{menuSimulationEnable, menuSimulationDisable}
		if d.simulationEnabled {
			m.labels[0] = tr(l, "开启（当前）", "Enable (current)")
			m.selected = 1
		} else {
			m.labels[1] = tr(l, "关闭（当前）", "Disable (current)")
		}
		return m
	}
	logs := tr(l, "展开系统日志", "Expand system logs")
	if d.systemExpanded {
		logs = tr(l, "收起系统日志", "Collapse system logs")
	}
	pause := tr(l, "暂停画面", "Pause display")
	if paused {
		pause = tr(l, "恢复画面", "Resume display")
	}
	motion := tr(l, "关闭动效", "Disable animation")
	if d.still {
		motion = tr(l, "开启动效", "Enable animation")
	}
	m.labels = []string{tr(l, "退出", "Quit"), logs, pause, tr(l, "筛选日志", "Filter logs"),
		tr(l, "查看连接", "Connections"), tr(l, "查看活跃频道", "Active channels"),
		motion, tr(l, "切换语言 · English", "Language · 中文")}
	m.actions = []menuAction{menuQuit, menuSystemLogs, menuPause, menuFilters, menuConnections, menuChannels, menuMotion, menuLanguage}
	if d.adminURL != "" {
		m.labels = append(m.labels, tr(l, "模拟测试设置", "Simulation settings"))
		m.actions = append(m.actions, menuSimulation)
		m.labels = append(m.labels, tr(l, "打开管理页面", "Open admin page"))
		m.actions = append(m.actions, menuOpenAdmin)
		if d.simulationEnabled {
			m.labels = append(m.labels, tr(l, "打开模拟页面", "Open simulation page"))
			m.actions = append(m.actions, menuOpenSimulation)
		}
	}
	return m
}

func (m *dashboardMenu) handle(screen tcell.Screen, key tcell.Key, now time.Time) menuAction {
	if arrow, ok := map[tcell.Key]visual.FanDirection{
		tcell.KeyLeft: visual.FanLeft, tcell.KeyRight: visual.FanRight,
		tcell.KeyUp: visual.FanUp, tcell.KeyDown: visual.FanDown,
	}[key]; ok {
		area := dashboardMenuArea(screen)
		plan := m.fanLayout(area, m.selected, m.parentLayout(area))
		switch plan.Direction.Action(arrow) {
		case visual.FanPrevious:
			key = tcell.KeyBacktab
		case visual.FanNext:
			key = tcell.KeyTab
		case visual.FanBack:
			key = tcell.KeyEscape
		case visual.FanEnter:
			action := m.actions[m.selected]
			if m.level == menuNone && (action == menuFilters || action == menuSimulation) {
				return action
			}
			return menuNone
		}
	}
	switch key {
	case tcell.KeyF1:
		m.open, m.changed = false, now
	case tcell.KeyEscape:
		if m.level != menuNone {
			return menuParent
		}
		m.open, m.changed = false, now
	case tcell.KeyTab, tcell.KeyBacktab:
		delta := 1
		if key == tcell.KeyBacktab {
			delta = -1
		}
		previous := m.selected
		options := visual.OptionList{Selected: previous}
		options.Move(len(m.actions), delta)
		m.selected, m.focusAt = options.Selected, now
		m.wrap = visual.FanWrap{}
		if !m.still && previous != m.selected && (previous+delta < 0 || previous+delta >= len(m.actions)) {
			m.wrap = visual.FanWrap{From: previous, To: m.selected, Started: now}
		}
	case tcell.KeyEnter:
		return m.actions[m.selected]
	}
	return menuNone
}

func (m *dashboardMenu) visible(now time.Time) bool {
	return m.open || !m.still && !m.changed.IsZero() && now.Sub(m.changed) < visual.FanCloseDuration
}

func (m *dashboardMenu) fanLayout(area visual.FanRect, selected int, parent *visual.FanLayout) visual.FanLayout {
	widths := make([]int, len(m.labels))
	for i, label := range m.labels {
		widths[i] = uniseg.StringWidth(label)
	}
	if parent != nil {
		attachment := *parent
		labelEnd := attachment.Anchor.X + attachment.Anchor.Width
		menuEnd := labelEnd
		for _, option := range parent.Options {
			menuEnd = max(menuEnd, option.X+option.Width)
		}
		if space := area.X + area.Width - menuEnd; attachment.Anchor.Width > 0 && space >= 10 {
			for i := range widths {
				widths[i] = min(widths[i], space-9)
			}
			attachment.Anchor.Width = menuEnd - attachment.Anchor.X
			child := visual.ChildFan(area, attachment, widths, selected)
			// Extend the stem across the unused part of the parent's selected row.
			if child.Direction == visual.FanRight && labelEnd < menuEnd {
				prefix := make([]visual.FanCell, 0, menuEnd-labelEnd)
				for x := labelEnd; x < menuEnd; x++ {
					prefix = append(prefix, visual.FanCell{FanPoint: visual.FanPoint{X: x, Y: attachment.Anchor.Y}, Glyph: '─'})
				}
				child.Connector = append(prefix, child.Connector...)
			}
			return child
		}
		return visual.ChildFan(area, *parent, widths, selected)
	}
	viewport := area
	viewport.Y = 0
	viewport.Height += area.Y
	return visual.PaneFan(viewport, area, widths, selected)
}

func dashboardMenuArea(screen tcell.Screen) visual.FanRect {
	w, h := screen.Size()
	return visual.FanRect{Y: 1, Width: w, Height: h - 1}
}

func (m *dashboardMenu) parentLayout(area visual.FanRect) *visual.FanLayout {
	if m.parent == nil {
		return nil
	}
	plan := m.parent.fanLayout(area, m.parent.selected, nil)
	right := area.X
	for _, option := range plan.Options {
		right = max(right, option.X+option.Width)
	}
	if room := area.X + area.Width - right; room < 10 && area.Width >= 28 {
		area.Width = max(area.Width/2, area.Width-22)
		plan = m.parent.fanLayout(area, m.parent.selected, nil)
	}
	return &plan
}

func (m *dashboardMenu) draw(screen tcell.Screen, now time.Time) {
	area := dashboardMenuArea(screen)
	if area.Width < 5 || area.Height < 3 {
		return
	}
	selected := m.selected
	if m.open && !m.still && m.wrap.Active(now) {
		selected = m.wrap.Selection(now)
	}
	elapsed := max(0, now.Sub(m.changed))
	if m.still {
		elapsed = visual.FanOpenDuration(len(m.labels))
	}

	parent := m.parentLayout(area)
	plan := m.fanLayout(area, selected, parent)
	frame := visual.FanAt(len(m.labels), elapsed, !m.open)
	shadeDashboardMenu(screen, area, plan.ShadeRegions(), frame.Shade)
	if parent != nil {
		shadeDashboardMenu(screen, area, parent.ShadeRegions(), 1)
		age := visual.FanOpenDuration(len(m.parent.labels))
		m.parent.drawFan(screen, *parent, visual.FanAt(len(m.parent.labels), age, false), now, true)
	}
	m.drawFan(screen, plan, frame, now, false)
}

func (m *dashboardMenu) drawFan(screen tcell.Screen, plan visual.FanLayout, frame visual.FanFrame, now time.Time, parent bool) {
	palette := visual.PaletteFor("black")
	for _, cell := range plan.Connector[:frame.ConnectorCells(plan)] {
		screen.Put(cell.X, cell.Y, string(cell.Glyph), dashboardBase.Foreground(tcell.NewHexColor(int32(palette.Accent))))
	}
	for _, option := range plan.Options {
		focused := option.Distance == 0
		opacity := frame.LabelOpacity(option.Distance)
		if parent && !focused {
			opacity *= .72
		}
		if opacity <= 0 {
			continue
		}
		fg := palette.Text
		if focused {
			fg = palette.Accent
		}
		fg = visual.Mix(palette.Background, fg, opacity)
		label := layout.Truncate(m.labels[option.Index], option.Width)
		if !focused || m.still || !m.open || parent {
			screen.PutStrStyled(option.X, option.Y, label, dashboardBase.Foreground(tcell.NewHexColor(int32(fg))).Bold(focused))
			continue
		}
		band := (visual.Sweep{Duration: visual.ButtonSweepDuration, Radius: 2.2}).Loop(now.Sub(m.focusAt), 750*time.Millisecond, option.Width)
		graphemes := uniseg.NewGraphemes(label)
		x := option.X
		for graphemes.Next() {
			color := visual.Mix(fg, palette.Highlight, band.Strength(x-option.X))
			screen.Put(x, option.Y, graphemes.Str(), dashboardBase.Foreground(tcell.NewHexColor(int32(color))).Bold(true))
			x += graphemes.Width()
		}
	}
}

func shadeDashboardMenu(screen tcell.Screen, area visual.FanRect, regions []visual.FanRect, opacity float64) {
	if opacity <= 0 || len(regions) == 0 {
		return
	}
	left, top := area.X+area.Width, area.Y+area.Height
	right, bottom := area.X, area.Y
	for _, region := range regions {
		left, right = min(left, region.X), max(right, region.X+region.Width)
		top, bottom = min(top, region.Y), max(bottom, region.Y+region.Height)
	}
	for y := max(area.Y, top-1); y < min(area.Y+area.Height, bottom+1); y++ {
		for x := max(area.X, left-2); x < min(area.X+area.Width, right+1); {
			glyph, style, width := screen.Get(x, y)
			dim := visual.FanShade(x, y, area, regions) * opacity
			if dim > 0 && glyph != "" {
				fg, _, _ := style.Decompose()
				if !fg.Valid() {
					fg = tcell.ColorWhite
				}
				faded := visual.Mix(visual.RGB(fg.TrueColor().Hex()), 0, dim)
				screen.Put(x, y, glyph, style.Foreground(tcell.NewHexColor(int32(faded))).Background(dashboardBlack))
			}
			x += max(1, width)
		}
	}
}
