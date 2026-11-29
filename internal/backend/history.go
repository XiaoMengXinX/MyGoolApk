package backend

import "time"

type BrowseHistoryItem struct {
	Target    LinkTarget
	Title     string
	Subtitle  string
	KindLabel string
	LogoURL   string
	ViewedAt  time.Time
}

type BrowseHistoryPage struct {
	Items   []BrowseHistoryItem
	HasMore bool
}
