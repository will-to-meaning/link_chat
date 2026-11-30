package live

import (
	"time"

	"github.com/gdamore/tcell/v2"
	visual "github.com/will-to-meaning/terminal_visuals"

	"link-chat/pkg/i18n"
	"link-chat/pkg/tui/anim"
	"link-chat/pkg/tui/layout"
)

type quitChoice int

const (
	quitHidden quitChoice = iota
	quitCancel
	quitConfirm
)

func (choice *quitChoice) handle(event *tcell.EventKey) bool {
	switch event.Key() {
	case tcell.KeyLeft:
		*choice = quitCancel
	case tcell.KeyRight:
		*choice = quitConfirm
	case tcell.KeyTab, tcell.KeyBacktab:
		if *choice == quitCancel {
			*choice = quitConfirm
		} else {
			*choice = quitCancel
		}
	case tcell.KeyEscape:
		*choice = quitHidden
	case tcell.KeyEnter:
		shutdown := *choice == quitConfirm
		*choice = quitHidden
		return shutdown
	}
	return false
}

func (choice quitChoice) animating(openAge, focusAge time.Duration) bool {
	return choice != quitHidden && (openAge < visual.DialogOpenDuration || focusAge < visual.ButtonSweepDuration)
}

func drawQuitDialog(screen tcell.Screen, choice quitChoice, openAge, focusAge time.Duration, lang i18n.Lang) {
	dimDashboard(screen)
	w, h := screen.Size()
	dialog := visual.Dialog{
		Title:   i18n.ShutdownConfirmTitle.Get(lang),
		Message: i18n.ShutdownConfirmBody.Get(lang),
		Buttons: []visual.DialogButton{
			{Label: i18n.Cancel.Get(lang)},
			{Label: i18n.ShutdownConfirmAction.Get(lang), Danger: true},
		},
		OpenAge:  openAge,
		FocusAge: focusAge,
	}
	if choice == quitConfirm {
		dialog.Selected = 1
	}
	dialog.Draw(w, h, visual.PaletteFor("black"), layout.StringWidth, layout.Truncate, func(x, y int, text string, style visual.DialogStyle) {
		st := tcell.StyleDefault.Foreground(tcell.NewHexColor(int32(style.Foreground))).
			Background(tcell.NewHexColor(int32(style.Background))).Bold(style.Bold)
		screen.PutStrStyled(x, y, text, st)
	})
	screen.Show()
}

func dimDashboard(screen tcell.Screen) {
	w, h := screen.Size()
	black := dashboardBlack
	for y := range h {
		for x := 0; x < w; {
			glyph, style, width := screen.Get(x, y)
			if glyph == " " {
				screen.Put(x, y, glyph, tcell.StyleDefault.Background(black))
			} else {
				fg, _, _ := style.Decompose()
				shadow := tcell.ColorDarkGray
				if fg.Valid() {
					shadow = anim.Blend(black.TrueColor(), fg.TrueColor(), 0.32)
				}
				screen.Put(x, y, glyph, style.Foreground(shadow).Background(black).Dim(true))
			}
			x += max(1, width)
		}
	}
}
