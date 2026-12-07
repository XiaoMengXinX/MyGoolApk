package backend

import "time"

type RecentVisit struct {
	ID, TargetType, TargetID string
	KindLabel                string
	Pinned                   bool
}

type BrowseHistoryItem struct {
	CloudID   string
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
