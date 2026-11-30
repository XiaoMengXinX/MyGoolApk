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
