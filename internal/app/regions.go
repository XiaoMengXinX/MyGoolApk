package app

import (
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// region is a province: its full name, the short one Coolapk keeps, and its
// cities, or a municipality's districts.
type region struct {
	name, short string
	cities      []regionPlace
}

// regionPlace is a city or a district: its full name and the short one
// Coolapk keeps.
type regionPlace struct {
	name, short string
}

func (r region) municipality() bool {
	switch r.short {
	case "北京", "天津", "上海", "重庆":
		return true
	}
	return false
}

// places is what the picker offers under r: a municipality's districts, or
// with districts false the municipality itself, as the second-hand city
// lists name it.
func (r region) places(districts bool) []regionPlace {
	if r.municipality() && !districts {
		return []regionPlace{{r.name, r.short}}
	}
	return r.cities
}

// matchRegion finds where province and city lie among chinaRegions, by the
// short names Coolapk keeps or the full ones; a city without its province is
// looked up in every province. ok is false when the city is not found, and
// the indexes then name the province alone, or the first one.
func matchRegion(province, city string, districts bool) (p, c int, ok bool) {
	province, city = strings.TrimSpace(province), strings.TrimSpace(city)
	named := func(place regionPlace, s string) bool {
		return s != "" && (place.short == s || place.name == s)
	}
	for i, r := range chinaRegions {
		if province != "" && !named(regionPlace{r.name, r.short}, province) {
			continue
		}
		if j := slices.IndexFunc(r.places(districts), func(place regionPlace) bool { return named(place, city) }); j >= 0 {
			return i, j, true
		}
		if province != "" {
			return i, 0, false
		}
	}
	return 0, 0, false
}

// regionPicker chooses a city on two wheels, as the birthday picker chooses
// a date: the provinces beside the places of the one shown (districts says
// whether a municipality offers its districts). It sets province and city to
// the short names Coolapk keeps. Turning to a province chooses its first
// place. Until one is chosen both stay "" and the wheels rest unhighlighted.
func regionPicker(cx *core.Scope, province, city *core.Signal[string], districts bool) core.Node {
	glass := isGlassUI(cx)
	chosen := func() bool { return city.Get() != "" }
	startP, startC, _ := matchRegion(province.GetUntracked(), city.GetUntracked(), districts)
	shown := core.NewSignal(cx, startP)
	at := core.NewSignal(cx, startC)
	places := core.NewMemoFunc(cx, func() []regionPlace { return chinaRegions[shown.Get()].places(districts) }, nil)
	var refs [2]core.Ref
	choose := func(p, c int) {
		if p != shown.GetUntracked() {
			shown.Set(p)
			refs[1].ScrollTo(core.Point{}, false)
		}
		r := chinaRegions[p]
		at.Set(c)
		province.Set(r.short)
		city.Set(r.places(districts)[c].short)
	}
	wheel := func(i int, id string, count func() int, name func(int) string, selected func() int, start int, pick func(int)) core.Node {
		// Two empty rows on each end let the first and last name reach the band.
		padding := core.View{Style: core.Style{Height: core.Pt(2 * birthdayRowHeight)}}
		return core.List{
			TestID: id, Ref: &refs[i], Count: count, HideIndicator: true,
			Style: fill, EstimatedSize: birthdayRowHeight, Header: padding, Footer: padding,
			ContentOffset: core.Point{Y: core.Points(start) * birthdayRowHeight},
			Behavior:      core.ScrollBehavior{SnapToInterval: birthdayRowHeight, NoBounces: true},
			OnScrollEnd: func(e core.ScrollEvent) {
				if e.Stale {
					return
				}
				n := max(0, min(int(math.Round(float64(e.Offset.Y/birthdayRowHeight))), count()-1))
				if n != core.Untracked(cx, selected) || !core.Untracked(cx, chosen) {
					pick(n)
				}
			},
			Row: func(cx *core.Scope, item core.ListRow) core.Node {
				label := func() string { return name(item.Index()) }
				isSelected := func() bool { return chosen() && item.Index() == selected() }
				cell := tap("", func() {
					n := item.Index()
					pick(n)
					refs[i].ScrollTo(core.Point{Y: core.Points(n) * birthdayRowHeight}, false)
				}, core.Style{Height: core.Pt(birthdayRowHeight), Padding: core.Symmetric(0, 8), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "",
					core.Text{ContentFunc: label, MaxLines: 1, Style: textStyle(textBody, 400), ClassFunc: func() string {
						if isSelected() {
							if glass {
								return "text-primary"
							}
							return "text-on-primary-container"
						}
						return "text-on-surface-variant/65"
					}})
				cell.Role, cell.LabelFunc, cell.Checked = core.RoleRadio, label, isSelected
				return cell
			},
		}
	}
	provinces := wheel(0, "region-province", func() int { return len(chinaRegions) },
		func(i int) string { return chinaRegions[i].name },
		shown.Get, startP, func(p int) { choose(p, 0) })
	cities := wheel(1, "region-city", func() int { return len(places.Get()) },
		func(i int) string {
			if list := places.Get(); i < len(list) {
				return list[i].name
			}
			return ""
		},
		at.Get, startC, func(c int) { choose(shown.GetUntracked(), c) })
	band := core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0),
			Top: core.Pt(2 * birthdayRowHeight), Height: core.Pt(birthdayRowHeight), CornerRadius: 14},
		ClassFunc: func() string {
			switch {
			case !chosen() && glass:
				return "bg-on-surface/8"
			case !chosen():
				return "bg-surface-container-high"
			case glass:
				return "bg-primary/20"
			}
			return "bg-primary-container"
		},
	}
	return row(core.Style{Height: core.Pt(5 * birthdayRowHeight), FlexShrink: core.NoShrink, Overflow: core.Hidden}, "",
		band, provinces, cities)
}
