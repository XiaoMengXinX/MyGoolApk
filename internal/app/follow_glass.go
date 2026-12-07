package app

import (
	"math"
	"runtime"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const followGlassComponent = "follow-glass"

// FollowGlassComponent registers the Apple-native Liquid Glass follow button
// whose press bounce, width morph, paint/shine dye and rolling label stay
// alive across follow/unfollow transitions.
func FollowGlassComponent() nsgo.Option {
	return nsgo.Component(followGlassComponent, newFollowGlass)
}

// followSpring models SwiftUI/Core Animation's (duration, bounce) spring,
// matching Telegram iOS's NewsSpring.
type followSpring struct {
	duration float64
	bounce   float64
}

func (s followSpring) omega() float64 {
	if s.duration <= 0 {
		return 0
	}
	return 2 * math.Pi / s.duration
}

func (s followSpring) dampingRatio() float64 {
	return max(0.01, 1-s.bounce)
}

func (s followSpring) settlingDuration() float64 {
	if s.duration <= 0 {
		return 0
	}
	zeta := s.dampingRatio()
	omega := s.omega()
	if zeta < 0.9999 {
		return min(2.0, -math.Log(0.002)/(zeta*omega))
	}
	return min(2.0, 9.5/omega)
}

// progress returns 0 -> 1 (overshooting past 1 when underdamped) at time t.
func (s followSpring) progress(t float64) float64 {
	if t <= 0 {
		return 0
	}
	omega := s.omega()
	if omega <= 0 {
		return 1
	}
	zeta := s.dampingRatio()
	if zeta < 0.9999 {
		omegaD := omega * math.Sqrt(1-zeta*zeta)
		env := math.Exp(-zeta * omega * t)
		return 1 - env*(math.Cos(omegaD*t)+(zeta*omega/omegaD)*math.Sin(omegaD*t))
	}
	return 1 - math.Exp(-omega*t)*(1+omega*t)
}

var (
	// Telegram iOS NewsSpring parameters for the Join capsule.
	followMorphSpring     = followSpring{duration: 0.60, bounce: 0.0}
	followPressDownSpring = followSpring{duration: 0.14, bounce: 0.30}
	followPressUpSpring   = followSpring{duration: 0.34, bounce: 0.68}
)

const (
	followPressScale      = 1.07
	followPaintInset      = 3.0
	followDyeDuration     = 0.42
	followRollDuration    = 0.50
	followRollStagger     = 0.55
	followRollLift        = 16.0
	followRollBlur        = 3.5
	followShineAngleRad   = 22.0 * math.Pi / 180.0
	followHapticDelay     = 0.25
	followHapticIntensity = 0.45
)

type followShineBand struct {
	halfWidth float64
	peak      float64
}

var followShineBands = [2]followShineBand{
	{halfWidth: 0.36, peak: 0.35},
	{halfWidth: 0.14, peak: 0.95},
}

// followDye holds the paint opacity and tilted diagonal shine sweep of a
// follow/unfollow transition (Telegram iOS's NewsIslandDye).
type followDye struct {
	fill       float64
	shine      float64
	shineAlpha float64
}

func followDyeStill(paint bool) followDye {
	if paint {
		return followDye{fill: 1, shine: -1, shineAlpha: 0}
	}
	return followDye{fill: 0, shine: -1, shineAlpha: 0}
}

func followRamp(t, a, b float64) float64 {
	if b <= a {
		if t >= b {
			return 1
		}
		return 0
	}
	return unit((t - a) / (b - a))
}

func followDyeAt(t float64, toPaint bool) followDye {
	t = min(max(t, 0), followDyeDuration)
	var fill float64
	if toPaint {
		fill = smooth(followRamp(t, 0.02, 0.30))
	} else {
		fill = 1 - smooth(followRamp(t, 0.06, 0.34))
	}
	sweep := smooth(followRamp(t, 0, 0.32))
	shineAlpha := math.Pow(math.Sin(math.Pi*min(1, t/0.32)), 0.6)
	return followDye{
		fill:       fill,
		shine:      -0.25 + 1.5*sweep,
		shineAlpha: shineAlpha,
	}
}

// followGlyphRoll describes one glyph's vertical displacement, opacity and blur
// during a rolling label transition (Telegram iOS's NewsLabelRoll).
type followGlyphRoll struct {
	dy    float64
	alpha float64
	blur  float64
}

func followRollProgress(u float64) float64 {
	u = unit(u)
	return 1 - math.Pow(1-u, 2.2)
}

func followRollLocal(p float64, index, count int) float64 {
	var f float64
	if count > 1 {
		f = float64(index) / float64(count-1)
	}
	return unit(p*(1+followRollStagger) - followRollStagger*f)
}

func followRollBackOut(x float64) float64 {
	const k = 1.7
	t := x - 1
	return 1 + (k+1)*t*t*t + k*t*t
}

func followRollOutgoing(local float64) followGlyphRoll {
	return followGlyphRoll{
		dy:    -followRollLift * local * local,
		alpha: 1 - min(1, local*1.4),
		blur:  local * followRollBlur,
	}
}

func followRollIncoming(local float64) followGlyphRoll {
	return followGlyphRoll{
		dy:    followRollLift * (1 - followRollBackOut(local)),
		alpha: min(1, local*1.6),
		blur:  (1 - local) * followRollBlur,
	}
}

func followBlendColor(a, b core.Color, t float64) core.Color {
	t = unit(t)
	r0, g0, b0, a0 := a.Components()
	r1, g1, b1, a1 := b.Components()
	r := uint8(math.Round((r0 + (r1-r0)*t) * 255))
	g := uint8(math.Round((g0 + (g1-g0)*t) * 255))
	bl := uint8(math.Round((b0 + (b1-b0)*t) * 255))
	al := uint8(math.Round((a0 + (a1-a0)*t) * 255))
	return core.Color(uint32(r)<<24 | uint32(g)<<16 | uint32(bl)<<8 | uint32(al))
}

// followMotion manages the live animation clocks for one follow capsule.
type followMotion struct {
	initialized bool
	followed    bool

	widthFrom  float64
	widthTo    float64
	widthStart float64
	hasWidth   bool

	dyeActive  bool
	dyeStart   float64
	dyeToPaint bool

	rollActive bool
	rollStart  float64

	pressActive bool
	pressFrom   float64
	pressTo     float64
	pressStart  float64
	pressSpring followSpring
	pressSettle float64
}

func (m *followMotion) setPressed(pressed bool, now float64, reduceMotion bool) {
	if reduceMotion {
		m.pressActive = false
		return
	}
	from := m.scale(now)
	m.pressActive = true
	m.pressFrom = from
	m.pressStart = now
	if pressed {
		m.pressTo = followPressScale
		m.pressSpring = followPressDownSpring
	} else {
		m.pressTo = 1
		m.pressSpring = followPressUpSpring
	}
	m.pressSettle = m.pressSpring.settlingDuration()
}

func (m *followMotion) updateState(followed bool, targetWidth, now float64, reduceMotion bool) (stateChanged bool) {
	if !m.initialized {
		m.initialized = true
		m.followed = followed
		m.widthFrom, m.widthTo, m.widthStart, m.hasWidth = targetWidth, targetWidth, now, true
		return false
	}
	if m.followed != followed {
		stateChanged = true
		m.followed = followed
		if !reduceMotion {
			m.dyeActive = true
			m.dyeStart = now
			m.dyeToPaint = !followed
			m.rollActive = true
			m.rollStart = now
		} else {
			m.dyeActive = false
			m.rollActive = false
		}
	}
	if !m.hasWidth || reduceMotion {
		m.widthFrom, m.widthTo, m.widthStart, m.hasWidth = targetWidth, targetWidth, now, true
	} else if math.Abs(m.widthTo-targetWidth) >= 0.5 {
		m.widthFrom = m.width(now)
		m.widthTo = targetWidth
		m.widthStart = now
	}
	return stateChanged
}

func (m *followMotion) width(now float64) float64 {
	if !m.hasWidth {
		return 0
	}
	if m.widthFrom == m.widthTo {
		return m.widthTo
	}
	t := now - m.widthStart
	if t >= followMorphSpring.settlingDuration() {
		return m.widthTo
	}
	return m.widthFrom + (m.widthTo-m.widthFrom)*followMorphSpring.progress(t)
}

func (m *followMotion) scale(now float64) float64 {
	if !m.pressActive {
		return 1
	}
	t := now - m.pressStart
	if t >= m.pressSettle {
		return m.pressTo
	}
	return m.pressFrom + (m.pressTo-m.pressFrom)*m.pressSpring.progress(t)
}

func (m *followMotion) dye(now float64) followDye {
	if m.dyeActive {
		t := now - m.dyeStart
		if t < followDyeDuration {
			return followDyeAt(t, m.dyeToPaint)
		}
		m.dyeActive = false
	}
	return followDyeStill(!m.followed)
}

func (m *followMotion) rollProgress(now float64) (p float64, active bool) {
	if !m.rollActive {
		return 0, false
	}
	t := now - m.rollStart
	if t >= followRollDuration {
		m.rollActive = false
		return 0, false
	}
	return followRollProgress(t / followRollDuration), true
}

func (m *followMotion) isMoving(now float64) bool {
	if m.dyeActive && now-m.dyeStart < followDyeDuration {
		return true
	}
	if m.rollActive && now-m.rollStart < followRollDuration {
		return true
	}
	if m.hasWidth && m.widthFrom != m.widthTo && now-m.widthStart < followMorphSpring.settlingDuration() {
		return true
	}
	if m.pressActive && now-m.pressStart < m.pressSettle {
		return true
	}
	return false
}

// followGlassSpec describes the visual state of a persistent Liquid Glass
// follow button.
type followGlassSpec struct {
	followed     bool
	enabled      bool
	clear        bool // clear glass over rich media (e.g. profile cover)
	reduceMotion bool
	resizing     bool

	title       string // current label ("关注" / "已关注" / "取消关注")
	icon        string // SF Symbol name for unfollowed state (e.g. "plus"), optional
	accessLabel string // accessibility label ("关注" / "取消关注")

	height     float64
	fontSize   float64
	hPad       float64
	accent     core.Color // primary paint color
	onAccent   core.Color // text/icon color on paint
	glassInk   core.Color // text color on resting glass
	surfaceBg  core.Color // macOS resize fallback background
	outlineCol core.Color // macOS resize fallback border
}

// followButtonSpec configures a persistent follow button across platforms.
type followButtonSpec struct {
	followed func() bool
	enabled  func() bool // optional; nil means always enabled
	onPress  func()

	height       core.Points
	hPad         core.Points // horizontal padding inside the capsule
	clearGlass   bool        // clear glass over cover photo
	unfollowIcon *symbol     // optional leading icon when unfollowed (e.g. &symbols.Add)
	unfollowSF   string      // matching SF Symbol name (e.g. "plus")

	followText    string // default "关注"
	followedText  string // default "已关注"
	followedLabel string // accessibility label when followed; default "取消关注"

	// Glass followed text color token (e.g. "text-on-surface-variant", "text-primary")
	// or explicit direct color (e.g. onCover).
	glassFollowedClass string
	glassFollowedColor core.Color

	// Non-glass styling
	nonGlassOutlined bool // detail page uses outlined pill; topic/user use filled/tonal
	nonGlassOnCover  bool // user page uses translucent white border over dark cover
}

func followActionButton(cx *core.Scope, spec followButtonSpec) core.Node {
	if spec.followText == "" {
		spec.followText = "关注"
	}
	if spec.followedText == "" {
		spec.followedText = "已关注"
	}
	if spec.followedLabel == "" {
		spec.followedLabel = "取消关注"
	}
	if spec.height <= 0 {
		spec.height = 36
	}
	if spec.hPad <= 0 {
		spec.hPad = 16
	}
	available := func() bool { return spec.enabled == nil || spec.enabled() }
	labelOf := func() string {
		if spec.followed() {
			return spec.followedLabel
		}
		return spec.followText
	}
	titleOf := func() string {
		if spec.followed() {
			return spec.followedText
		}
		return spec.followText
	}
	press := func() {
		if available() && spec.onPress != nil {
			spec.onPress()
		}
	}

	if isGlassUI(cx) {
		scale := effectiveTextScale(cx)
		fontSize := float64(textSecondary * scale)
		// Reserve a stable slot wide enough for either label so the capsule can
		// morph its width cleanly from its trailing edge without reflowing siblings.
		estWidth := func(text string, hasIcon bool) core.Points {
			w := core.Points(utf8.RuneCountInString(text))*textSecondary*scale + 2*spec.hPad + 8
			if hasIcon {
				w += 20
			}
			return max(w, spec.height+24)
		}
		slotW := max(estWidth(spec.followText, spec.unfollowSF != ""), estWidth(spec.followedText, false))
		slotStyle := core.Style{
			Width:          core.Pt(slotW),
			Height:         core.Pt(spec.height),
			FlexShrink:     core.NoShrink,
			AlignItems:     core.AlignEnd,
			JustifyContent: core.JustifyCenter,
			Overflow:       core.Visible,
		}
		native := core.Native{
			Component: followGlassComponent,
			Style:     fillAbs,
			PropsFunc: func() map[string]any {
				palette := cx.Palette()
				accent, _ := palette.Color("primary")
				onAccent, _ := palette.Color("on-primary")
				surfaceBg, _ := palette.Color("surface-container-low")
				outlineCol, _ := palette.Color("outline-variant")
				glassInk := spec.glassFollowedColor
				if glassInk == 0 {
					glassInk = nativeGlassInk(cx, spec.glassFollowedClass)
				}
				followed := spec.followed()
				iconName := ""
				if !followed {
					iconName = spec.unfollowSF
				}
				return map[string]any{
					"spec": followGlassSpec{
						followed:     followed,
						enabled:      available(),
						clear:        spec.clearGlass,
						reduceMotion: cx.Env().ReduceMotion(),
						resizing:     isMacResizing(cx),
						title:        titleOf(),
						icon:         iconName,
						accessLabel:  labelOf(),
						height:       float64(spec.height),
						fontSize:     fontSize,
						hPad:         float64(spec.hPad),
						accent:       accent,
						onAccent:     onAccent,
						glassInk:     glassInk,
						surfaceBg:    surfaceBg,
						outlineCol:   outlineCol,
					},
				}
			},
			OnEvent: func(name string, _ any) {
				if name == "press" {
					press()
				}
			},
		}
		// Keep a hidden reactive text node so headless tests (nsgotest) can query
		// text:已关注 and press role:button 关注 / role:button 取消关注.
		children := []core.Node{native}
		if runtime.GOOS != "ios" {
			hidden := core.View{
				PointerEvents:               core.PointerEventsNone,
				AccessibilityElementsHidden: func() bool { return true },
				Style:                       core.Style{Opacity: core.Alpha(0)},
				Children:                    []core.Node{core.Text{ContentFunc: titleOf, MaxLines: 1, Style: textStyle(textSecondary, 600)}},
			}
			children = append([]core.Node{hidden}, children...)
		}
		v := core.View{
			Style:    slotStyle,
			HitSlop:  core.Symmetric(6, 0),
			Children: children,
		}
		if runtime.GOOS != "ios" {
			v.Role = core.RoleButton
			v.LabelFunc = labelOf
			v.OnPress = func(core.PressEvent) { press() }
			v.Disabled = func() bool { return !available() }
		}
		return v
	}

	// Non-glass persistent follow button: never tears down on state change,
	// animating background/border/opacity cleanly across platforms.
	transition := core.Transition{
		Duration:   200 * time.Millisecond,
		Easing:     emphasized,
		Properties: core.TransitionBackground | core.TransitionOpacity,
	}
	baseStyle := core.Style{
		Direction:      core.Row,
		Height:         core.Pt(spec.height),
		Padding:        core.Symmetric(0, spec.hPad),
		CornerRadius:   spec.height / 2,
		BorderCurve:    core.BorderCurveContinuous,
		Gap:            6,
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
		FlexShrink:     core.NoShrink,
		Overflow:       core.Hidden,
		Transition:     transition,
		Disabled:       &core.Style{Opacity: core.Alpha(0.4)},
	}
	if spec.nonGlassOutlined || spec.nonGlassOnCover {
		baseStyle.BorderWidth = 1
	}

	var kids []core.Node
	if spec.unfollowIcon != nil {
		kids = append(kids, core.Show{
			When: func() bool { return !spec.followed() },
			Then: func(*core.Scope) core.Node { return icon(spec.unfollowIcon, 18, "text-on-primary") },
		})
	}
	textNode := core.Text{
		ContentFunc: titleOf,
		MaxLines:    1,
		Style:       textStyle(textSecondary, 500),
		ClassFunc: func() string {
			followed := spec.followed()
			if spec.nonGlassOnCover {
				if followed {
					return "text-white"
				}
				return "text-on-primary"
			}
			if spec.nonGlassOutlined {
				if followed {
					return "text-on-surface-variant"
				}
				return "text-primary"
			}
			if followed {
				return "text-on-primary-container"
			}
			return "text-on-primary"
		},
	}
	if spec.nonGlassOnCover {
		textNode.StyleFunc = func() core.Style {
			if spec.followed() {
				return core.Style{Color: onCover}
			}
			return core.Style{}
		}
	}
	kids = append(kids, textNode)

	button := tap("", press, baseStyle, "", kids...)
	button.LabelFunc = labelOf
	button.Disabled = func() bool { return !available() }
	button.HitSlop = core.Symmetric(8, 0)
	button.ClassFunc = func() string {
		followed := spec.followed()
		if spec.nonGlassOnCover {
			if followed {
				return ""
			}
			return "bg-primary border-transparent"
		}
		if spec.nonGlassOutlined {
			if followed {
				return "border-outline-variant"
			}
			return "border-primary"
		}
		if followed {
			return "bg-primary-container"
		}
		return "bg-primary"
	}
	if spec.nonGlassOnCover {
		button.StyleFunc = func() core.Style {
			if spec.followed() {
				return core.Style{BorderColor: onCoverDim}
			}
			return core.Style{BorderColor: core.Transparent}
		}
	}
	return button
}
