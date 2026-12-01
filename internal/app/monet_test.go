package app

import (
	"strings"
	"testing"
)

func TestMonetSurfaceHierarchy(t *testing.T) {
	const tones = "ffffff,fcfcfc,f0f0f0,e2e2e2,c6c6c6,ababab,919191,777777,5e5e5e,474747,303030,191919,000000"
	theme := themeWith(monetRoles(strings.Repeat(tones+",", 4) + tones))
	roles := []string{"surface-container-lowest", "background", "surface-container-low",
		"surface-container", "surface-container-high", "surface-container-highest"}
	for i := 1; i < len(roles); i++ {
		previous, current := roles[i-1], roles[i]
		lightPrevious, _ := theme.Light.Color(previous)
		lightCurrent, _ := theme.Light.Color(current)
		darkPrevious, _ := theme.Dark.Color(previous)
		darkCurrent, _ := theme.Dark.Color(current)
		if lightPrevious <= lightCurrent || darkPrevious >= darkCurrent {
			t.Fatalf("%s and %s are out of tonal order in the Monet palette", previous, current)
		}
	}
}

func TestMonetDefaultsOnAndKeepsOptOut(t *testing.T) {
	dir := t.TempDir()
	loc := loadLocalState(dir)
	if !loc.Monet {
		t.Fatal("Monet should be enabled by default")
	}
	loc.Monet = false
	(&App{local: loc, dir: dir}).saveLocalState()
	if loadLocalState(dir).Monet {
		t.Fatal("the saved opt-out should persist")
	}
}
