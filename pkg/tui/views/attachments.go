package views

import (
	"fmt"

	"github.com/gdamore/tcell/v2"

	"link-chat/pkg/protocol"
	"link-chat/pkg/tui/layout"
	"link-chat/pkg/tui/widget"
)

func AttachmentLabel(part protocol.Attachment) string {
	return part.Name + " · " + AttachmentSize(part.Size)
}

func AttachmentSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.3g GiB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

type AttachmentDialogModel struct {
	Title, Detail, Hint string
	Rows                []string
	Selected            int
	Editing             bool
}

func (v Dialog) RenderAttachment(s tcell.Screen, w, h int, m AttachmentDialogModel) {
	lines := max(1, len(m.Rows))
	if m.Detail != "" {
		lines++
	}
	box := centred(w, h, min(w-4, 66), min(h-2, min(11, lines+5)))
	if box.W < 8 || box.H < 5 {
		return
	}
	widget.NewCanvas(s, v.T, widget.Rect{X: box.X - 1, Y: box.Y - 1, W: box.W + 2, H: box.H + 2}).Fill(v.T.Base())
	c := widget.NewCanvas(s, v.T, box)
	v.paintSurface(c)
	c.BoxTitle(m.Title, v.T.BorderStyle(), v.T.Heading())
	y := 2
	if m.Detail != "" {
		c.TextFill(2, y, box.W-4, m.Detail, v.T.SurfaceMuted())
		y++
	}
	visible := max(0, box.H-y-3)
	start := max(0, m.Selected-visible+1)
	for i := start; i < min(start+visible, len(m.Rows)); i++ {
		style := v.T.SurfaceStyle()
		if i == m.Selected {
			style = v.T.Selected()
		}
		c.TextFill(2, y+i-start, box.W-4, m.Rows[i], style)
	}
	c.TextFill(2, box.H-2, box.W-4, m.Hint, v.T.SurfaceMuted())
	if m.Editing && len(m.Rows) == 1 && visible > 0 {
		s.ShowCursor(box.X+2+min(box.W-5, layout.StringWidth(m.Rows[0])), box.Y+y)
	}
}
