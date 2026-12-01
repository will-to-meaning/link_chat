package app

import (
	"sync"
	"time"
)

type inlineNotices struct {
	mu     sync.Mutex
	active map[*string]inlineNotice
}

type inlineNotice struct {
	text  string
	until time.Time
}

func (a *App) setInlineNotice(field *string, text string) {
	n := &a.formNotices
	n.mu.Lock()
	defer n.mu.Unlock()
	*field = text
	if text == "" {
		delete(n.active, field)
		return
	}
	if n.active == nil {
		n.active = make(map[*string]inlineNotice)
	}
	n.active[field] = inlineNotice{text: text, until: nowTime().Add(statusLife)}
}

func (n *inlineNotices) expire(now time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for field, notice := range n.active {
		if *field != notice.text {
			delete(n.active, field)
		} else if !now.Before(notice.until) {
			*field = ""
			delete(n.active, field)
		}
	}
}
