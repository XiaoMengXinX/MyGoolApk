package backend

type MainConfig struct {
	Home, Digital, Discovery TabConfig
	SearchKeywords           []string
}

type TabConfig struct {
	Tabs    []ConfiguredTab
	Default string
}

type ConfiguredTab struct {
	Name, Title, URL string
	Fixed, Hidden    bool
}

// AccountCard is a card on the signed-in account's My page. The manager
// marks the position of the section's configuration button.
type AccountCard struct {
	ID      string
	Manager bool
	Fixed   bool
	Card    Card
}
