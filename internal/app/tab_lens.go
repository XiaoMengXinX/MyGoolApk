package app

import (
	"math"
	"runtime"
	"sort"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const tabLensComponent = "tab-lens"

// TabLensComponent registers the Apple-native Liquid Lens folder tab strip
// modeled after Telegram iOS's HorizontalTabsComponent + LiquidLensView.
func TabLensComponent() nsgo.Option {
	return nsgo.Component(tabLensComponent, newTabLens)
}

const (
	tabLensInset         = 3.0
	tabLensLiftedInset   = 6.0
	tabLensMacLiftInset  = 3.0
	tabLensHangTime      = 0.23
	tabLensTapHoldTime   = 0.25
	tabLensSwipeHoldTime = 0.06
	tabLensLiftResponse  = 0.25
	tabLensMoveResponse  = 0.3832
	tabLensMoveDamping   = 0.88
)

// tabLensSpan is one tab's horizontal frame inside the strip's content coordinates.
type tabLensSpan struct {
	x     float64
	width float64
}

func (s tabLensSpan) midX() float64 { return s.x + s.width/2 }

// tabLensSlotWidths mirrors Telegram iOS's horizontalTabsFillSlotWidths:
// when all tabs fit inside availableWidth (+ paddingAllowance), narrower tabs
// grow to a shared width while wide tabs keep their own width; otherwise nil
// is returned and the row scrolls at each tab's natural width.
func tabLensSlotWidths(itemWidths []float64, availableWidth, paddingAllowance float64) []float64 {
	n := len(itemWidths)
	if n == 0 {
		return nil
	}
	total := 0.0
	for _, w := range itemWidths {
		total += w
	}
	if availableWidth <= 0 || total > availableWidth+paddingAllowance {
		return nil
	}
	exact := make([]float64, n)
	if total > availableWidth {
		reduction := (total - availableWidth) / float64(n)
		for i, w := range itemWidths {
			exact[i] = max(0, w-reduction)
		}
	} else {
		sorted := append([]float64(nil), itemWidths...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] > sorted[j] })
		remainingW := availableWidth
		remainingN := n
		commonW := availableWidth
		for _, w := range sorted {
			commonW = remainingW / float64(remainingN)
			if w <= commonW {
				break
			}
			remainingW -= w
			remainingN--
		}
		for i, w := range itemWidths {
			exact[i] = max(w, commonW)
		}
	}
	out := make([]float64, n)
	exactEdge := 0.0
	edge := 0.0
	for i, w := range exact {
		exactEdge += w
		nextEdge := math.Round(exactEdge)
		if i == n-1 {
			nextEdge = availableWidth
		}
		out[i] = max(0, nextEdge-edge)
		edge = nextEdge
	}
	return out
}

// tabLensLayout computes each tab's span and the total content width.
func tabLensLayout(itemWidths []float64, viewportWidth float64) (spans []tabLensSpan, contentWidth float64, fills bool) {
	n := len(itemWidths)
	if n == 0 {
		return nil, 0, false
	}
	if slotWidths := tabLensSlotWidths(itemWidths, viewportWidth, 12.0); slotWidths != nil {
		spans = make([]tabLensSpan, n)
		x := 0.0
		for i, w := range slotWidths {
			spans[i] = tabLensSpan{x: x, width: w}
			x += w
		}
		return spans, viewportWidth, true
	}
	spans = make([]tabLensSpan, n)
	x := 0.0
	for i, w := range itemWidths {
		rw := math.Ceil(w)
		spans[i] = tabLensSpan{x: x, width: rw}
		x += rw
	}
	return spans, x, false
}

// tabLensInterpolateSpan linearly interpolates both position and width across
// fractional tab indices so the lens smoothly morphs width between tabs.
func tabLensInterpolateSpan(spans []tabLensSpan, pos float64) tabLensSpan {
	n := len(spans)
	if n == 0 {
		return tabLensSpan{}
	}
	if pos <= 0 {
		return spans[0]
	}
	if pos >= float64(n-1) {
		return spans[n-1]
	}
	lo := int(math.Floor(pos))
	hi := min(n-1, lo+1)
	frac := pos - float64(lo)
	a, b := spans[lo], spans[hi]
	return tabLensSpan{
		x:     a.x + (b.x-a.x)*frac,
		width: a.width + (b.width-a.width)*frac,
	}
}

// tabLensTargetScroll centers span inside viewportWidth when content overflows.
func tabLensTargetScroll(span tabLensSpan, contentWidth, viewportWidth float64) float64 {
	maxScroll := contentWidth - viewportWidth
	if maxScroll <= 0 {
		return 0
	}
	target := span.midX() - viewportWidth/2
	return min(max(target, 0), maxScroll)
}

// liquidLensFlex mirrors Telegram iOS's LiquidLensFlex (UIKitCore 27
// _UIFlexInteractionSpec smallLoupe/loupe variant).
type liquidLensFlex struct {
	scaleX float64
	scaleY float64
	driftX float64
	driftY float64
}

var liquidLensFlexIdentity = liquidLensFlex{scaleX: 1, scaleY: 1}

type liquidLensFlexSpec struct {
	movementScalePoints         float64
	movementMinScale            float64
	movementMaxScale            float64
	movementNormalizationFactor float64
	response                    float64
	dampingRatio                float64
	trackingResponse            float64
	trackingDampingRatio        float64
}

func newLiquidLensFlexSpec(w, h float64) liquidLensFlexSpec {
	frac := (min(w, h) - 37.0) / (70.0 - 37.0)
	if math.IsNaN(frac) || math.IsInf(frac, 0) || frac < 0 {
		frac = 0
	}
	frac = min(frac, 1)
	return liquidLensFlexSpec{
		movementScalePoints:         lensLerp(frac, 10.0, 100.0),
		movementMinScale:            lensLerp(frac, 0.90, 0.75),
		movementMaxScale:            lensLerp(frac, 1.10, 1.15),
		movementNormalizationFactor: lensLerp(frac, 2000.0, 2500.0),
		response:                    lensLerp(frac, 0.444, 0.50),
		dampingRatio:                lensLerp(frac, 0.56, 1.0),
		trackingResponse:            lensLerp(frac, 0.444, 0.50),
		trackingDampingRatio:        lensLerp(frac, 0.56, 0.90),
	}
}

func (s liquidLensFlexSpec) scaleRange(dim float64) (lo, hi float64) {
	if dim <= 0 {
		return 1, 1
	}
	return max(s.movementMinScale, (dim-s.movementScalePoints)/dim),
		min((dim+s.movementScalePoints)/dim, s.movementMaxScale)
}

func liquidLensFlexTarget(w, h, vx, vy, ax, ay float64) liquidLensFlex {
	spec := newLiquidLensFlexSpec(w, h)
	minX, maxX := spec.scaleRange(w)
	minY, maxY := spec.scaleRange(h)
	normX := ax / spec.movementNormalizationFactor
	normY := ay / spec.movementNormalizationFactor
	res := liquidLensFlexIdentity
	if normX != 0 && !math.IsNaN(normX) {
		stretch := lensSoftClamp(lensLerp(normX, 1.0, maxX), minX, maxX)
		res.scaleX += stretch - 1.0
		res.driftX += (1.0 - stretch) * 0.5 * w * lensDir(vx)
		res.scaleY += lensSoftClamp(lensLerp(normX, 1.0, minY), minY, maxY) - 1.0
	}
	if normY != 0 && !math.IsNaN(normY) {
		stretch := lensSoftClamp(lensLerp(normY, 1.0, maxY), minY, maxY)
		res.scaleY += stretch - 1.0
		res.driftY += (1.0 - stretch) * 0.5 * h * lensDir(vy)
		res.scaleX += lensSoftClamp(lensLerp(normY, 1.0, minX), minX, maxX) - 1.0
	}
	return res
}

type liquidLensMotion struct {
	hasPos   bool
	posX     float64
	posY     float64
	time     float64
	hasVel   bool
	velX     float64
	velY     float64
	hasAccel bool
	accelX   float64
	accelY   float64
}

func (m *liquidLensMotion) reset(x, y, now float64) {
	*m = liquidLensMotion{hasPos: true, posX: x, posY: y, time: now}
}

func (m *liquidLensMotion) add(sampleX, sampleY, now float64) {
	if !m.hasPos {
		m.hasPos, m.posX, m.posY, m.time = true, sampleX, sampleY, now
		return
	}
	dt := now - m.time
	if dt <= 0 {
		return
	}
	weight := 1.0 - math.Pow(0.7, dt*120.0)
	fx := lensLerp(weight, m.posX, sampleX)
	fy := lensLerp(weight, m.posY, sampleY)
	svx := (fx - m.posX) / dt
	svy := (fy - m.posY) / dt
	vx, vy := svx, svy
	if m.hasVel {
		vx = lensLerp(weight, m.velX, svx)
		vy = lensLerp(weight, m.velY, svy)
	}
	sax := (math.Abs(vx) - math.Abs(m.velX)) / dt
	say := (math.Abs(vy) - math.Abs(m.velY)) / dt
	ax, ay := sax, say
	if m.hasAccel {
		ax = lensLerp(weight, m.accelX, sax)
		ay = lensLerp(weight, m.accelY, say)
	}
	m.posX, m.posY, m.time = fx, fy, now
	m.velX, m.velY, m.hasVel = vx, vy, true
	m.accelX, m.accelY, m.hasAccel = ax, ay, true
}

type liquidLensFlexAnimator struct {
	flex liquidLensFlex
	vel  liquidLensFlex
}

func newLiquidLensFlexAnimator() liquidLensFlexAnimator {
	return liquidLensFlexAnimator{flex: liquidLensFlexIdentity}
}

func (a *liquidLensFlexAnimator) reset() {
	a.flex = liquidLensFlexIdentity
	a.vel = liquidLensFlex{}
}

func (a *liquidLensFlexAnimator) isSettled() bool {
	return math.Abs(a.flex.scaleX-1) < 0.0005 &&
		math.Abs(a.flex.scaleY-1) < 0.0005 &&
		math.Abs(a.flex.driftX) < 0.01 &&
		math.Abs(a.flex.driftY) < 0.01 &&
		math.Abs(a.vel.scaleX) < 0.005 &&
		math.Abs(a.vel.scaleY) < 0.005 &&
		math.Abs(a.vel.driftX) < 0.1 &&
		math.Abs(a.vel.driftY) < 0.1
}

func (a *liquidLensFlexAnimator) step(target liquidLensFlex, w, h float64, tracking bool, dt float64) {
	spec := newLiquidLensFlexSpec(w, h)
	response, dampingRatio := spec.response, spec.dampingRatio
	if tracking {
		response, dampingRatio = spec.trackingResponse, spec.trackingDampingRatio
	}
	stiffness := math.Pow(2*math.Pi/response, 2)
	damping := 4 * math.Pi * dampingRatio / response

	rem := max(0, min(dt, 0.1))
	for rem > 0 {
		step := min(rem, 1.0/480.0)
		rem -= step
		lensSpringStep(&a.flex.scaleX, &a.vel.scaleX, target.scaleX, stiffness, damping, step)
		lensSpringStep(&a.flex.scaleY, &a.vel.scaleY, target.scaleY, stiffness, damping, step)
		lensSpringStep(&a.flex.driftX, &a.vel.driftX, target.driftX, stiffness, damping, step)
		lensSpringStep(&a.flex.driftY, &a.vel.driftY, target.driftY, stiffness, damping, step)
	}
}

func lensLerp(t, a, b float64) float64 { return (1-t)*a + t*b }

func lensSoftClamp(v, lo, hi float64) float64 {
	reach := (hi - lo) / 3.0
	if reach <= 0 {
		return min(max(v, lo), hi)
	}
	if v < lo {
		return lo + reach*math.Tanh(0.55*(v-lo)/reach)
	}
	if v > hi {
		return hi + reach*math.Tanh(0.55*(v-hi)/reach)
	}
	return v
}

func lensDir(v float64) float64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

func lensSpringStep(val, vel *float64, target, stiffness, damping, dt float64) {
	force := -stiffness*(*val-target) - damping*(*vel)
	*vel += force * dt
	*val += *vel * dt
}

// tabLensEngine drives the live position, width, lift state and LiquidLensFlex
// deformation of a folder tab strip.
type tabLensEngine struct {
	initialized  bool
	reduceMotion bool

	spans    []tabLensSpan
	selected int

	// Current visual lens rect (in strip content coordinates) and spring velocities.
	curX, curW float64
	velX, velW float64
	// Target lens rect.
	dstX, dstW float64
	// Whether the lens tracks a live pager offset directly (drag) or springs to dst.
	trackingOffset bool
	lastOffset     float64
	lastPos        float64
	lastOffsetAt   float64
	hasOffset      bool

	// Lift state machine (Telegram's lensHangTime + temporaryLiftTimer).
	lifted     bool
	liftStart  float64
	liftUntil  float64
	liftAmount float64
	liftVel    float64
	scrubbing  bool
	flexActive bool
	lastStepAt float64
	motion     liquidLensMotion
	flexAnim   liquidLensFlexAnimator
}

func newTabLensEngine() tabLensEngine {
	return tabLensEngine{flexAnim: newLiquidLensFlexAnimator()}
}

func (e *tabLensEngine) setLayout(spans []tabLensSpan, selected int, now float64) {
	if e.trackingOffset && !e.isTrackingSwipe(now) {
		e.trackingOffset = false
	}
	wasMoving := e.isMoving(now)
	prevSelected := e.selected
	e.spans = spans
	if len(spans) == 0 {
		return
	}
	selected = max(0, min(selected, len(spans)-1))
	e.selected = selected
	target := spans[selected]
	if !e.initialized {
		e.initialized = true
		e.curX, e.curW = target.x, target.width
		e.dstX, e.dstW = target.x, target.width
		e.lastStepAt = now
		e.motion.reset(target.midX(), 0, now)
		return
	}
	if e.trackingOffset {
		// Re-project the active swipe position onto the updated spans when the
		// tab bar resizes (e.g. a trailing sort button docks right after a swipe).
		span := tabLensInterpolateSpan(spans, e.lastPos)
		e.curX, e.curW = span.x, span.width
		e.dstX, e.dstW = span.x, span.width
		e.velX, e.velW = 0, 0
		return
	}
	if !e.scrubbing {
		e.dstX, e.dstW = target.x, target.width
		if e.reduceMotion || (selected == prevSelected && !e.lifted && !wasMoving) {
			e.curX, e.curW = target.x, target.width
			e.velX, e.velW = 0, 0
		}
	}
}

func (e *tabLensEngine) selectTab(index int, animated bool, now float64) bool {
	if len(e.spans) == 0 {
		e.selected = index
		return false
	}
	wasMoving := e.isMoving(now)
	index = max(0, min(index, len(e.spans)-1))
	changed := index != e.selected
	e.selected = index
	target := e.spans[index]
	e.trackingOffset = false
	e.dstX, e.dstW = target.x, target.width
	if !e.initialized || !animated || e.reduceMotion {
		e.initialized = true
		e.curX, e.curW = target.x, target.width
		e.velX, e.velW = 0, 0
		e.lifted = false
		e.liftAmount, e.liftVel = 0, 0
		e.flexActive = false
		e.flexAnim.reset()
		e.lastStepAt = now
		return changed
	}
	if changed {
		if !wasMoving {
			e.lastStepAt = now
		}
		e.triggerLift(now, tabLensTapHoldTime)
	}
	return changed
}

func (e *tabLensEngine) isTrackingSwipe(now float64) bool {
	return e.trackingOffset && !e.lifted && e.lastOffsetAt > 0 && now-e.lastOffsetAt < 0.30
}

func (e *tabLensEngine) syncSwipeSelected(index int) {
	if len(e.spans) == 0 {
		e.selected = index
		return
	}
	index = max(0, min(index, len(e.spans)-1))
	e.selected = index
	target := e.spans[index]
	e.dstX, e.dstW = target.x, target.width
	if math.Abs(e.lastPos-float64(index)) < 0.01 {
		e.trackingOffset = false
		e.curX, e.curW = target.x, target.width
		e.velX, e.velW = 0, 0
	}
}

func (e *tabLensEngine) setPagerOffset(offset, pageWidth, now float64) {
	if len(e.spans) < 2 || pageWidth <= 0 {
		return
	}
	if e.scrubbing {
		return
	}
	if !e.hasOffset {
		e.hasOffset = true
		e.lastOffset = offset
		e.lastPos = offset / pageWidth
		return
	}
	delta := math.Abs(offset - e.lastOffset)
	e.lastOffset = offset
	if delta < 0.05 {
		return
	}
	pos := offset / pageWidth
	span := tabLensInterpolateSpan(e.spans, pos)
	e.trackingOffset = true
	e.lastPos = pos
	e.lastOffsetAt = now
	e.dstX, e.dstW = span.x, span.width
	// Follow continuous page motion directly without lifting the Liquid Glass
	// lens (matching Telegram iOS: page swipes glide the resting pill; only
	// taps and tab-bar scrubs lift the glass droplet). Never call stepTo here
	// because NSGo delivers animated props inside CATransaction disableActions.
	e.curX, e.curW = span.x, span.width
	e.velX, e.velW = 0, 0
}

func (e *tabLensEngine) beginScrub(contentX, now float64) {
	if len(e.spans) == 0 {
		return
	}
	if !e.isMoving(now) {
		e.lastStepAt = now
	}
	e.scrubbing = true
	e.trackingOffset = false
	if !e.reduceMotion {
		e.triggerLift(now, tabLensTapHoldTime)
	}
	e.moveScrub(contentX, now)
}

func (e *tabLensEngine) moveScrub(contentX, now float64) {
	if !e.scrubbing || len(e.spans) == 0 {
		return
	}
	// Map finger X smoothly across tab centers so width morphs continuously too.
	n := len(e.spans)
	pos := 0.0
	if contentX <= e.spans[0].midX() {
		pos = 0
	} else if contentX >= e.spans[n-1].midX() {
		pos = float64(n - 1)
	} else {
		for i := 0; i < n-1; i++ {
			a, b := e.spans[i].midX(), e.spans[i+1].midX()
			if contentX >= a && contentX <= b && b > a {
				pos = float64(i) + (contentX-a)/(b-a)
				break
			}
		}
	}
	span := tabLensInterpolateSpan(e.spans, pos)
	e.dstX, e.dstW = span.x, span.width
	e.curX, e.curW = span.x, span.width
	e.velX, e.velW = 0, 0
	e.liftUntil = max(e.liftUntil, now+tabLensSwipeHoldTime)
}

func (e *tabLensEngine) endScrub(contentX, now float64) int {
	if len(e.spans) == 0 {
		e.scrubbing = false
		return e.selected
	}
	best := 0
	bestDist := math.Abs(contentX - e.spans[0].midX())
	for i := 1; i < len(e.spans); i++ {
		if d := math.Abs(contentX - e.spans[i].midX()); d < bestDist {
			bestDist = d
			best = i
		}
	}
	e.scrubbing = false
	e.trackingOffset = false
	e.selected = best
	target := e.spans[best]
	e.dstX, e.dstW = target.x, target.width
	e.liftUntil = max(e.liftStart+tabLensHangTime, now+0.08)
	return best
}

func (e *tabLensEngine) triggerLift(now, hold float64) {
	if e.reduceMotion {
		return
	}
	if !e.isMoving(now) {
		e.lastStepAt = now
	}
	if !e.lifted {
		e.lifted = true
		e.liftStart = now
		e.flexActive = true
		e.motion.reset(e.curX+e.curW/2, 0, now)
	}
	wantUntil := max(e.liftStart+tabLensHangTime, now+hold)
	if wantUntil > e.liftUntil {
		e.liftUntil = wantUntil
	}
}

func (e *tabLensEngine) stepTo(now, lensHeight float64) {
	if !e.initialized {
		return
	}
	if e.lastStepAt <= 0 {
		e.lastStepAt = now
		return
	}
	dt := now - e.lastStepAt
	if dt <= 0 {
		return
	}
	e.lastStepAt = now
	if dt > 0.1 {
		dt = 0.1
	}

	if e.lifted && !e.scrubbing && now >= e.liftUntil && now >= e.liftStart+tabLensHangTime {
		e.lifted = false
	}

	// Step spring for position & width when not directly pinned to pager offset.
	if !e.trackingOffset && !e.scrubbing {
		stiffness := math.Pow(2*math.Pi/tabLensMoveResponse, 2)
		damping := 4 * math.Pi * tabLensMoveDamping / tabLensMoveResponse
		rem := dt
		for rem > 0 {
			step := min(rem, 1.0/480.0)
			rem -= step
			lensSpringStep(&e.curX, &e.velX, e.dstX, stiffness, damping, step)
			lensSpringStep(&e.curW, &e.velW, e.dstW, stiffness, damping, step)
		}
		if math.Abs(e.curX-e.dstX) < 0.05 && math.Abs(e.velX) < 0.5 &&
			math.Abs(e.curW-e.dstW) < 0.05 && math.Abs(e.velW) < 0.5 {
			e.curX, e.curW = e.dstX, e.dstW
			e.velX, e.velW = 0, 0
		}
	}

	// Step lift spring (critically damped, response = 0.25s, matching LiquidLensView.liftSpringResponse).
	liftTarget := 0.0
	if e.lifted {
		liftTarget = 1.0
	}
	liftStiffness := math.Pow(2*math.Pi/tabLensLiftResponse, 2)
	liftDamping := 4 * math.Pi * 1.0 / tabLensLiftResponse
	rem := dt
	for rem > 0 {
		step := min(rem, 1.0/480.0)
		rem -= step
		lensSpringStep(&e.liftAmount, &e.liftVel, liftTarget, liftStiffness, liftDamping, step)
	}
	if !e.lifted && e.liftAmount < 0.002 && math.Abs(e.liftVel) < 0.01 {
		e.liftAmount, e.liftVel = 0, 0
		e.flexActive = false
	}
	if e.lifted && math.Abs(e.liftAmount-1) < 0.002 && math.Abs(e.liftVel) < 0.01 {
		e.liftAmount, e.liftVel = 1, 0
	}

	// Step LiquidLensFlex (squash, stretch, drift).
	w := max(e.curW, 1)
	h := max(lensHeight, 1)
	targetFlex := liquidLensFlexIdentity
	if e.flexActive && !e.reduceMotion {
		e.motion.add(e.curX+w/2, 0, now)
		targetFlex = liquidLensFlexTarget(w, h, e.motion.velX, e.motion.velY, e.motion.accelX, e.motion.accelY)
	}
	e.flexAnim.step(targetFlex, w, h, e.flexActive, dt)
}

func (e *tabLensEngine) isMoving(now float64) bool {
	if !e.initialized || e.reduceMotion {
		return false
	}
	if e.lifted || e.scrubbing {
		return true
	}
	if e.liftAmount > 0.002 || math.Abs(e.liftVel) > 0.01 {
		return true
	}
	if !e.trackingOffset && (math.Abs(e.curX-e.dstX) >= 0.05 || math.Abs(e.curW-e.dstW) >= 0.05 || math.Abs(e.velX) >= 0.5 || math.Abs(e.velW) >= 0.5) {
		return true
	}
	if !e.flexAnim.isSettled() {
		return true
	}
	return false
}

// tabLensConfig is passed to the native tab-lens component.
type tabLensConfig struct {
	titles       []string
	selected     int
	pageWidth    float64
	fontSize     float64
	ink          core.Color
	accent       core.Color
	restingPill  core.Color
	reduceMotion bool
	resizing     bool
}

type glassTabLensOpts struct {
	titles     []string
	selected   func() int
	pos        func() float32 // optional fractional position for non-native fallback
	pageWidth  func() core.Points
	offset     core.AnimatedNode
	tabRefs    []*core.Ref
	capsuleH   core.Points
	liquidSort bool
	onSelect   func(int)
	onReselect func(int)
}

func glassTabLensCapsule(cx *core.Scope, opts glassTabLensOpts) core.Node {
	n := len(opts.titles)
	capsuleH := opts.capsuleH
	if capsuleH <= 0 {
		capsuleH = glassTabCapsuleHeight(cx)
	}
	segmentH := capsuleH - 2*glassTabInset
	makeConfig := func() tabLensConfig {
		palette := cx.Palette()
		ink, _ := palette.Color("on-surface-variant")
		accent, _ := palette.Color("primary")
		return tabLensConfig{
			titles:       opts.titles,
			selected:     opts.selected(),
			pageWidth:    float64(opts.pageWidth()),
			fontSize:     float64(textSecondary * effectiveTextScale(cx)),
			ink:          ink,
			accent:       accent,
			restingPill:  accent.Faded(0.16),
			reduceMotion: cx.Env().ReduceMotion(),
			resizing:     isMacResizing(cx),
		}
	}

	// Real iOS Liquid Glass: native UIScrollView + _UILiquidLensView (with public
	// UIGlassEffect fallback) owns scrolling, refraction, flex and scrubbing.
	if runtime.GOOS == "ios" && isIOSGlass(cx) {
		return core.View{
			Style: fill.Merge(core.Style{
				Height:     core.Pt(capsuleH),
				FlexShrink: core.NoShrink,
				Overflow:   core.Visible,
			}),
			Children: []core.Node{
				core.Native{
					Component: tabLensComponent,
					Style:     fillAbs,
					PropsFunc: func() map[string]any {
						props := map[string]any{"config": makeConfig()}
						if opts.offset != nil {
							props["offset"] = opts.offset
						}
						return props
					},
					OnEvent: func(name string, data any) {
						idx, ok := data.(int)
						if !ok || idx < 0 || idx >= n {
							return
						}
						switch name {
						case "select":
							if opts.onSelect != nil {
								opts.onSelect(idx)
							}
						case "reselect":
							if opts.onReselect != nil {
								opts.onReselect(idx)
							}
						}
					},
				},
			},
		}
	}

	// macOS Liquid Glass and headless iOS-mocked tests: Go lays out RoleTab items
	// inside sideScroll for clicks, wheel/drag scrolling, hover and nsgotest.
	// On real macOS Glass, macTabLens renders the lifted NSGlassEffectView droplet
	// + LiquidLensFlex + masked accent labels right over the capsule.
	useMacLens := runtime.GOOS == "darwin" && isMacGlass(cx)
	spans := make([]tabLensSpan, n)
	laid := core.NewSignal(cx, 0)
	capsuleW := core.NewSignal(cx, core.Points(0))
	var naturalWidth core.Points = 8
	textScale := effectiveTextScale(cx)
	for _, title := range opts.titles {
		naturalWidth += max(48, core.Points(utf8.RuneCountInString(title))*15*textScale+28)
	}
	evenFill := core.NewMemo(cx, func() bool {
		cw := capsuleW.Get()
		return cw > 0 && n > 0 && naturalWidth <= cw
	})

	tabs := make([]core.Node, n)
	for i, title := range opts.titles {
		i, title := i, title
		tabStyle := core.Style{
			Height:         core.Pt(segmentH),
			Padding:        core.Symmetric(0, 14),
			CornerRadius:   segmentH / 2,
			BorderCurve:    core.BorderCurveContinuous,
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
			Overflow:       core.Hidden,
		}
		var textStyleExtra core.Style
		if useMacLens {
			textStyleExtra = core.Style{Opacity: core.Alpha(0)}
		}
		labelNode := core.Text{
			Content:  title,
			MaxLines: 1,
			Style:    textStyle(textSecondary, 500).Merge(textStyleExtra),
			Class:    "text-on-surface-variant",
			ClassFunc: func() string {
				if opts.pos != nil {
					if abs32(opts.pos()-float32(i)) < 0.5 {
						return "text-primary"
					}
					return "text-on-surface-variant"
				}
				if opts.selected() == i {
					return "text-primary"
				}
				return "text-on-surface-variant"
			},
		}
		var ref *core.Ref
		if i < len(opts.tabRefs) {
			ref = opts.tabRefs[i]
		}
		tabView := core.View{
			Ref:   ref,
			Role:  core.RoleTab,
			Label: title,
			Style: tabStyle,
			StyleFunc: func() core.Style {
				if evenFill.Get() {
					return core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Padding: core.Symmetric(0, 4)}
				}
				return core.Style{}
			},
			OnLayout: func(b core.Bounds) {
				sp := tabLensSpan{x: float64(b.Origin.X), width: float64(b.Size.Width)}
				if math.Abs(sp.x-spans[i].x) >= 0.5 || math.Abs(sp.width-spans[i].width) >= 0.5 {
					spans[i] = sp
					laid.Set(laid.GetUntracked() + 1)
				}
			},
			OnPress: func(core.PressEvent) {
				if opts.selected() == i {
					if opts.onReselect != nil {
						opts.onReselect(i)
					}
					return
				}
				if opts.onSelect != nil {
					opts.onSelect(i)
				}
			},
			Children: []core.Node{labelNode},
		}
		tabs[i] = pressable(tabView)
	}

	scrollX := core.NewAnimatedValue(cx, 0)
	var rowChildren []core.Node
	if !useMacLens {
		// Headless/fallback sliding pill sized to each tab's actual width.
		pillW := func() core.Points {
			laid.Get()
			idx := opts.selected()
			if idx >= 0 && idx < len(spans) && spans[idx].width > 0 {
				return core.Points(spans[idx].width)
			}
			if evenFill.Get() && n > 0 {
				return max((capsuleW.Get()-8)/core.Points(n)-4, 48)
			}
			return 54
		}
		move := core.NewMemoFunc(cx, func() core.AnimatedNode {
			laid.Get()
			w := float64(opts.pageWidth())
			if n < 2 || w <= 0 || opts.offset == nil {
				return nil
			}
			in, out := make([]float64, n), make([]float64, n)
			for i, sp := range spans {
				in[i], out[i] = float64(i)*w, sp.x
			}
			return core.Interpolate(opts.offset, core.Interpolation{Input: in, Output: out, Extrapolate: core.ExtrapolateClamp})
		}, func(a, b core.AnimatedNode) bool { return false })
		pill := core.View{
			PointerEvents: core.PointerEventsNone,
			Class:         "bg-primary/16",
			Style: core.Style{
				Position: core.Absolute, Top: core.Pt(glassTabInset), Left: core.Pt(0), Height: core.Pt(segmentH),
				CornerRadius: segmentH / 2, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden,
			},
			StyleFunc: func() core.Style {
				pw := pillW()
				if m := move.Get(); m != nil {
					return core.Style{Width: core.Pt(pw), Animated: &core.AnimatedStyle{TranslateX: m}}
				}
				if len(spans) > 0 {
					return core.Style{Width: core.Pt(pw), Left: core.Pt(core.Points(spans[0].x))}
				}
				return core.Style{Width: core.Pt(pw)}
			},
		}
		rowChildren = append([]core.Node{pill}, tabs...)
	} else {
		rowChildren = tabs
	}

	tabRow := core.View{
		Style: core.Style{Direction: core.Row, Height: core.Pct(100), Padding: core.Symmetric(0, 4), AlignItems: core.AlignCenter},
		StyleFunc: func() core.Style {
			if evenFill.Get() {
				return core.Style{Width: core.Pt(capsuleW.Get())}
			}
			return core.Style{}
		},
		Children: rowChildren,
	}
	scroll := sideScroll{
		OffsetValues: core.AnimatedXY{X: scrollX},
		Style:        core.Style{Height: core.Pt(capsuleH)},
		Children:     []core.Node{tabRow},
	}

	capsuleChildren := []core.Node{scroll}
	if useMacLens {
		lensOverlay := core.View{
			PointerEvents: core.PointerEventsNone,
			Style:         fillAbs,
			Children: []core.Node{
				core.Native{
					Component: tabLensComponent,
					Style:     fillAbs,
					PropsFunc: func() map[string]any {
						laid.Get()
						copied := append([]tabLensSpan(nil), spans...)
						props := map[string]any{
							"config":  makeConfig(),
							"spans":   copied,
							"scrollX": scrollX,
						}
						if opts.offset != nil {
							props["offset"] = opts.offset
						}
						return props
					},
				},
			},
		}
		capsuleChildren = append(capsuleChildren, lensOverlay)
	}

	revealed := false
	return core.View{
		Style: fill.Merge(core.Style{
			Height:       core.Pt(capsuleH),
			CornerRadius: capsuleH / 2,
			BorderCurve:  core.BorderCurveContinuous,
			Overflow:     core.Visible,
		}),
		StyleFunc: func() core.Style { return glassSurfaceStyle(cx, capsuleH/2, false) },
		OnLayout: func(b core.Bounds) {
			if b.Size.Width > 0 {
				previous := capsuleW.GetUntracked()
				if absPoints(b.Size.Width-previous) >= 0.5 {
					capsuleW.Set(b.Size.Width)
				}
				if !revealed || (opts.liquidSort && b.Size.Width < previous-0.5) {
					revealed = true
					idx := opts.selected()
					if idx >= 0 && idx < len(opts.tabRefs) && opts.tabRefs[idx] != nil {
						opts.tabRefs[idx].Reveal(core.RevealOptions{})
					}
				}
			}
		},
		Children: capsuleChildren,
	}
}
