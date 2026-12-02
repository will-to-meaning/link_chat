package live

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"

	"link-chat/pkg/tui/widget"
)

type workspacePane struct {
	bounds widget.Rect
	items  []widget.Rect
	title  string
	users  bool
}

type workspaceLayout struct {
	users, channels widget.Rect
	activity        [4]widget.Rect
}

func detailWorkspacePanes(w, h int, title, statusTitle string) []workspacePane {
	return []workspacePane{
		{bounds: detailWorkspaceBounds(w, h), title: title},
		{bounds: widget.Rect{W: w, H: 1}, title: statusTitle},
	}
}

func detailWorkspaceBounds(w, h int) widget.Rect {
	return widget.Rect{X: 1, Y: 2, W: max(0, w-2), H: max(0, h-2)}
}
func clipText(text string, width int) string {
	text = singleLine(text)
	if width <= 0 {
		return ""
	}
	if uniseg.StringWidth(text) <= width {
		return text
	}
	ellipsis := "…"
	limit := width - uniseg.StringWidth(ellipsis)
	if limit < 0 {
		return ""
	}
	var prefix strings.Builder
	graphemes := uniseg.NewGraphemes(text)
	for graphemes.Next() && graphemes.Width() <= limit {
		prefix.WriteString(graphemes.Str())
		limit -= graphemes.Width()
	}
	return prefix.String() + ellipsis
}

func dashboardWorkspace(w, h int) workspaceLayout {
	var layout workspaceLayout
	if w < 8 || h < 6 {
		return layout
	}
	x, width := 1, w-2
	const top = 2
	if h < 12 || w < 24 {
		layout.users = widget.Rect{X: x, Y: top, W: width, H: h - top}
		return layout
	}
	logHeight := min(9, max(3, h/3))
	columns := 4
	if w < 56 && h >= 16 {
		columns = 2
		logHeight = max(logHeight, 7)
	}
	logTop := h - logHeight
	mainHeight := logTop - top - 1
	layout.users = widget.Rect{X: x, Y: top, W: width, H: mainHeight}
	if w >= 45 {
		channelWidth := min(36, max(17, width/4))
		layout.users.W -= channelWidth + 1
		layout.channels = widget.Rect{X: x + layout.users.W + 1, Y: top, W: channelWidth, H: mainHeight}
	}
	rowWidth := width - columns + 1
	for i := range layout.activity {
		col, row := i%columns, i/columns
		left, right := col*rowWidth/columns, (col+1)*rowWidth/columns
		if columns == 4 && width >= 68 {
			left, right = panelBounds(rowWidth, col)
		}
		y, height := logTop, logHeight
		if columns == 2 {
			first := (logHeight - 1) / 2
			if row == 0 {
				height = first
			} else {
				y += first + 1
				height -= first + 1
			}
		}
		layout.activity[i] = widget.Rect{X: x + left + col, Y: y, W: right - left, H: height}
	}
	return layout
}

var workspaceBorder = dashboardBase.Foreground(tcell.NewHexColor(0x537384))

func paneContent(r widget.Rect) widget.Rect {
	edge := uniseg.StringWidth("│")
	return widget.Rect{X: r.X + edge, Y: r.Y + 1, W: max(0, r.W-2*edge), H: max(0, r.H-2)}
}

func drawWorkspaceFrame(screen tcell.Screen, r widget.Rect, style tcell.Style) {
	edge := uniseg.StringWidth("│")
	corner := uniseg.StringWidth("╭")
	if r.H < 3 || r.W < 2*max(corner, edge)+1 {
		return
	}
	for _, row := range []struct {
		y           int
		left, right string
	}{
		{r.Y, "╭", "╮"}, {r.Y + r.H - 1, "╰", "╯"},
	} {
		leftWidth, rightWidth := uniseg.StringWidth(row.left), uniseg.StringWidth(row.right)
		screen.PutStrStyled(r.X, row.y, row.left, style)
		drawRule(screen, r.X+leftWidth, row.y, r.W-leftWidth-rightWidth, style)
		screen.PutStrStyled(r.X+r.W-rightWidth, row.y, row.right, style)
	}
	for y := r.Y + 1; y < r.Y+r.H-1; y++ {
		screen.PutStrStyled(r.X, y, "│", style)
		screen.PutStrStyled(r.X+r.W-edge, y, "│", style)
	}
}

type userPlacement struct {
	userID, name string
	line         widget.Rect
}

type userScatter struct {
	area       widget.Rect
	placements []userPlacement
	overflow   *widget.Rect
}

func (d *dashboard) scatterUsers(area widget.Rect) userScatter {
	if d.scatter != nil && d.scatter.area == area {
		return *d.scatter
	}
	scatter := userScatter{area: area}
	type freeSpan struct{ x, y, width int }
	var free []freeSpan
	// Rows between usernames are reserved for the message paths.
	for y := area.Y; y+1 < area.Y+area.H; y += 2 {
		free = append(free, freeSpan{area.X, y, area.W})
	}
	rng := rand.New(rand.NewPCG(d.scatterSeed, uint64(area.W)<<32|uint64(area.H)))
	ids := d.orderedUsers()
	for _, id := range ids {
		if len(free) == 0 || area.W <= 0 {
			break
		}
		name := clipText(d.users[id].Name, area.W)
		width := uniseg.StringWidth(name)
		if width == 0 {
			continue
		}
		slots := 0
		for _, span := range free {
			slots += max(0, span.width-width+1)
		}
		if slots == 0 {
			continue
		}
		slot := rng.IntN(slots)
		for i, span := range free {
			choices := max(0, span.width-width+1)
			if slot >= choices {
				slot -= choices
				continue
			}
			x := span.x + slot
			scatter.placements = append(scatter.placements, userPlacement{id, name, widget.Rect{X: x, Y: span.y, W: width, H: 1}})
			free[i] = free[len(free)-1]
			free = free[:len(free)-1]
			if left := x - 1 - span.x; left > 0 {
				free = append(free, freeSpan{span.x, span.y, left})
			}
			right := x + width + 1
			if size := span.x + span.width - right; size > 0 {
				free = append(free, freeSpan{right, span.y, size})
			}
			break
		}
	}
	if len(scatter.placements) < len(ids) && area.W > 0 && area.H > 0 {
		y := area.Y + area.H - 1
		scatter.overflow = &widget.Rect{X: area.X, Y: y, W: area.W, H: 1}
	}
	d.scatter = &scatter
	return scatter
}

func (d *dashboard) drawUsers(screen tcell.Screen, area widget.Rect, now time.Time) (map[string]point, *point, []widget.Rect) {
	scatter := d.scatterUsers(area)
	rows := make(map[string]point, len(scatter.placements))
	items := make([]widget.Rect, 0, len(scatter.placements))
	for _, p := range scatter.placements {
		u := d.users[p.userID]
		style := userStyle(u, now)
		at := point{p.line.X, p.line.Y}
		if !d.still && d.vipExpiries[u.ID] > now.UnixMilli() {
			drawVIPName(screen, at, p.line.X+p.line.W, u, style, now)
		} else {
			screen.PutStrStyled(at.x, at.y, p.name, style)
		}
		rows[p.userID] = point{at.x, at.y + 1}
		items = append(items, p.line)
	}
	var more *point
	if r := scatter.overflow; r != nil {
		text := fmt.Sprintf(tr(d.lang, "还有 %d 人", "%d more users"), len(d.users)-len(rows))
		put(screen, r.X, r.Y, r.X+r.W, muted, text)
		items = append(items, *r)
		more = &point{r.X - 1, r.Y}
	}
	return rows, more, items
}
