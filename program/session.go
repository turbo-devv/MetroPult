package main

import (
	"strings"
	"time"
)

// newSession names a session so that two of them can be told apart: every game window has the same title.
func newSession(id string, studio bool, title string, started int64) Session {
	title = strings.TrimSpace(title)
	if studio && !strings.Contains(title, "Studio") {
		title = strings.TrimSpace("Studio " + title)
	}
	if title == "" {
		title = "Roblox"
	}
	if started > 0 {
		title += ", запущен в " + time.Unix(started, 0).Format("15:04")
	}
	return Session{ID: id, Name: title, Studio: studio}
}
