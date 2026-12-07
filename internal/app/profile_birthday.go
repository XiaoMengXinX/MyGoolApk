package app

import (
	"math"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

const (
	birthdayYear = iota
	birthdayMonth
	birthdayDay
)

const birthdayRowHeight core.Points = 48

func birthdayPicker(cx *core.Scope, date *core.Signal[time.Time], now time.Time) core.Node {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start := date.GetUntracked()
	if start.IsZero() || start.After(today) {
		start = today
	}
	selected := core.NewSignal(cx, start)
	glass := isGlassUI(cx)
	var refs [3]core.Ref
	wheels := make([]core.Node, 0, len(refs))

	for part, suffix := range [...]string{"年", "月", "日"} {
		partValue := core.NewMemo(cx, func() int { return birthdayParts(selected.Get())[part] })
		limit := core.NewMemo(cx, func() int { return birthdayLimit(today, birthdayParts(selected.Get()), part) })
		indexOf := func(value int) int {
			if part == birthdayYear {
				return today.Year() - value
			}
			return value - 1
		}
		valueAt := func(index int) int {
			if part == birthdayYear {
				return today.Year() - index
			}
			return index + 1
		}
		offset := func(value int) core.Point {
			return core.Point{Y: core.Points(indexOf(value)) * birthdayRowHeight}
		}
		selectValue := func(value int) {
			previous := birthdayParts(selected.GetUntracked())
			next := previous
			next[part] = value
			next[birthdayMonth] = min(next[birthdayMonth], birthdayLimit(today, next, birthdayMonth))
			next[birthdayDay] = min(next[birthdayDay], birthdayLimit(today, next, birthdayDay))
			picked := time.Date(next[0], time.Month(next[1]), next[2], 0, 0, 0, 0, time.UTC)
			selected.Set(picked)
			date.Set(picked)
			for i := part + 1; i < len(next); i++ {
				if next[i] != previous[i] {
					refs[i].ScrollTo(core.Point{Y: core.Points(next[i]-1) * birthdayRowHeight}, false)
				}
			}
		}
		// Two empty rows on each end let the first and last value reach the band.
		padding := core.View{Style: core.Style{Height: core.Pt(2 * birthdayRowHeight)}}
		style := fill
		if part == birthdayYear {
			style.FlexGrow = 1.25
		}
		wheels = append(wheels, core.List{
			TestID: "birthday-" + [...]string{"year", "month", "day"}[part],
			Ref:    &refs[part], Count: limit.Get, HideIndicator: true,
			Style: style, EstimatedSize: birthdayRowHeight, Header: padding, Footer: padding,
			ContentOffset: offset(partValue.GetUntracked()),
			Behavior:      core.ScrollBehavior{SnapToInterval: birthdayRowHeight, NoBounces: true},
			OnScrollEnd: func(e core.ScrollEvent) {
				if e.Stale {
					return
				}
				value := valueAt(max(0, min(int(math.Round(float64(e.Offset.Y/birthdayRowHeight))), limit.GetUntracked()-1)))
				if value != partValue.GetUntracked() {
					selectValue(value)
				}
			},
			Row: func(cx *core.Scope, item core.ListRow) core.Node {
				value := func() int { return valueAt(item.Index()) }
				number := func() string { return strconv.Itoa(value()) }
				title := func() string { return number() + suffix }
				isSelected := func() bool { return !date.Get().IsZero() && value() == partValue.Get() }
				cell := tap("", func() {
					n := core.Untracked(cx, value)
					selectValue(n)
					refs[part].ScrollTo(offset(n), false)
				}, core.Style{Height: core.Pt(birthdayRowHeight), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "",
					core.Text{SpansFunc: func() []core.Span {
						return []core.Span{{Content: number()}, {Content: suffix, Style: core.Style{FontSize: zoomed(textCaption)}}}
					}, MaxLines: 1, Style: textStyle(textTitle, 400), ClassFunc: func() string {
						if isSelected() {
							if glass {
								return "text-primary"
							}
							return "text-on-primary-container"
						}
						return "text-on-surface-variant/65"
					}})
				cell.Role, cell.LabelFunc, cell.Checked = core.RoleRadio, title, isSelected
				return cell
			},
		})
	}

	band := core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0),
			Top: core.Pt(2 * birthdayRowHeight), Height: core.Pt(birthdayRowHeight), CornerRadius: 14},
		ClassFunc: func() string {
			if date.Get().IsZero() {
				if glass {
					return "bg-on-surface/8"
				}
				return "bg-surface-container-high"
			}
			if glass {
				return "bg-primary/20"
			}
			return "bg-primary-container"
		},
	}
	wheelRow := row(core.Style{Height: core.Pt(5 * birthdayRowHeight), FlexShrink: core.NoShrink, Overflow: core.Hidden}, "",
		append([]core.Node{band}, wheels...)...)
	return wheelRow
}

func birthdayParts(date time.Time) [3]int {
	return [3]int{date.Year(), int(date.Month()), date.Day()}
}

func birthdayLimit(today time.Time, parts [3]int, part int) int {
	year, month := parts[birthdayYear], time.Month(parts[birthdayMonth])
	switch part {
	case birthdayYear:
		return today.Year()
	case birthdayMonth:
		if year == today.Year() {
			return int(today.Month())
		}
		return 12
	default:
		if year == today.Year() && month == today.Month() {
			return today.Day()
		}
		return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	}
}
