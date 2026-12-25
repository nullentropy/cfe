package main

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"

	caution "github.com/nullentropy/caution"
)

const (
	stepEvery = 16 * time.Millisecond
	gibIdle   = 4 * time.Second

	lensStep  = 0.22
	chaseStep = 0.20
	turnStep  = 0.05
	driftStep = 0.01

	orbitSpin  = 0.0016
	streetOdds = 0.72

	legLead    = 250 * time.Millisecond
	clockNear  = 50 * time.Millisecond
	clockLimit = 600.0
)

func lagOf(perStep float64) float64 { return -stepEvery.Seconds() / math.Log(1-perStep) }

var (
	lensLag  = lagOf(lensStep)
	chaseLag = lagOf(chaseStep)
	turnLag  = lagOf(turnStep)
	driftLag = lagOf(driftStep)
)

const (
	camTX = iota
	camTY
	camTZ
	camDist
	camAZ
	camEL
	camVals
)

func (o orbit) vals() [camVals]float64 {
	return [camVals]float64{o.tx, o.ty, o.tz, o.dist, o.az, o.el}
}

func orbitOf(v [camVals]float64) orbit {
	return orbit{tx: v[camTX], ty: v[camTY], tz: v[camTZ], dist: v[camDist], az: v[camAZ], el: v[camEL]}
}

func (o orbit) movedFrom(b orbit) bool {
	return math.Abs(o.az-b.az) > 1e-5 ||
		math.Abs(o.el-b.el) > 1e-5 ||
		math.Abs(o.dist-b.dist) > 1e-4 ||
		math.Hypot(o.tx-b.tx, o.tz-b.tz) > 1e-4 ||
		math.Abs(o.ty-b.ty) > 1e-4
}

type glide struct {
	tgt, orb float64
	to, vel  float64
	lag      float64
}

func (m *glide) ease(to, lag float64)         { m.to, m.vel, m.lag = to, 0, lag }
func (m *glide) chase(from, vel, lag float64) { m.to, m.vel, m.lag = from, vel, lag }

func (m *glide) cruise(vel, lag float64) { m.to, m.vel, m.lag = m.tgt+vel*lag, vel, lag }

func (m glide) coef() (p, v, b, c float64) {
	b = (m.tgt - m.to + m.vel*m.lag) * m.lag / (m.lag - lensLag)
	p = m.to - m.vel*(m.lag+lensLag)
	return p, m.vel, b, m.orb - p - b
}

func (m glide) at(t float64) (tgt, orb float64) {
	e := math.Exp(-t / m.lag)
	p, v, b, c := m.coef()
	tgt = m.to + m.vel*(t-m.lag) + (m.tgt-m.to+m.vel*m.lag)*e
	return tgt, p + v*t + b*e + c*math.Exp(-t/lensLag)
}

type leg struct {
	c0  float64
	val [camVals]glide
}

func legFrom(c float64, tgt, orb orbit) leg {
	turns := math.Round(tgt.az/(2*math.Pi)) * 2 * math.Pi
	tgt.az -= turns
	orb.az -= turns
	l := leg{c0: c}
	tv, ov := tgt.vals(), orb.vals()
	for i := range l.val {
		l.val[i] = glide{tgt: tv[i], orb: ov[i], to: tv[i], lag: turnLag}
	}
	return l
}

func holdLeg(o orbit) leg { return legFrom(0, o, o) }

func (l leg) at(c float64) (tgt, orb orbit) {
	var tv, ov [camVals]float64
	for i, m := range l.val {
		tv[i], ov[i] = m.at(max(c-l.c0, 0))
	}
	return orbitOf(tv), orbitOf(ov)
}

func (l leg) uniforms(slot string, u map[string]float64) {
	u["u_"+slot+"t"] = l.c0
	for i, m := range l.val {
		p, v, b, c := m.coef()
		n := strconv.Itoa(i)
		u["u_"+slot+"p"+n], u["u_"+slot+"v"+n] = p, v
		u["u_"+slot+"b"+n], u["u_"+slot+"c"+n] = b, c
		u["u_"+slot+"k"+n] = m.lag
	}
}

func cameraGLSL() string {
	var sb strings.Builder
	sb.WriteString("  float o0, o1, o2, o3, o4, o5;\n")
	for _, slot := range []string{"b", "a"} {
		if slot == "b" {
			sb.WriteString("  if (u_clock >= u_bt) {\n    float lt = u_clock - u_bt;\n")
		} else {
			sb.WriteString("  } else {\n    float lt = max(u_clock - u_at, 0.0);\n")
		}
		sb.WriteString("    float le = exp(-lt * LENS);\n")
		for i := range camVals {
			fmt.Fprintf(&sb, "    o%[2]d = glide(u_%[1]sp%[2]d, u_%[1]sv%[2]d, u_%[1]sb%[2]d, u_%[1]sc%[2]d, u_%[1]sk%[2]d, lt, le);\n", slot, i)
		}
	}
	sb.WriteString("  }\n")
	return sb.String()
}

type street struct {
	axis   int
	lane   float64
	from   float64
	end    float64
	dir    float64
	half   float64
	speed  float64
	legs   int
	atExit bool
}

func (g *gibson) after(d time.Duration, fn func()) {
	time.AfterFunc(max(d, 0), func() { g.post(fn) })
}

func (g *gibson) take(then func()) {
	g.lastAct = time.Now()
	g.idleGen++
	if !g.idle {
		if then != nil {
			then()
		}
		return
	}
	if then != nil {
		g.onCatch = append(g.onCatch, then)
	}
	if g.catching {
		return
	}
	g.catching = true
	scene := g.scene
	scene.SetUniform(caution.URate, 0)
	g.readClock(func(c float64) {
		if g.scene == scene && g.catching {
			g.catch(c)
		}
	})
}

func (g *gibson) steer(fn func()) {
	if !g.isOpen() || g.busy() {
		return
	}
	g.take(func() {
		if !g.isOpen() || g.busy() {
			return
		}
		g.drive()
		fn()
	})
}

func (g *gibson) drive() {
	if g.stopStep != nil || g.idle {
		return
	}
	stop := make(chan struct{})
	g.stopStep = stop
	go func() {
		tick := time.NewTicker(stepEvery)
		defer tick.Stop()
		for {
			select {
			case <-g.done:
				return
			case <-stop:
				return
			case <-tick.C:
				g.post(func() {
					if g.stopStep == stop {
						g.step()
					}
				})
			}
		}
	}()
}

func (g *gibson) halt() {
	if g.stopStep != nil {
		close(g.stopStep)
		g.stopStep = nil
	}
}

func (g *gibson) step() {
	if (g.panning || g.orbiting) && time.Since(g.lastAct) > 1200*time.Millisecond {
		g.panning, g.orbiting = false, false
	}
	g.tgt.clamp()
	before := g.orb
	g.orb = lerpOrbit(g.orb, g.tgt, lensStep)
	g.orb.clamp()
	switch {
	case g.orb.movedFrom(before):
		g.cam = g.orb.toPose()
		g.pushCam(0)
		if g.panning || g.orbiting {
			g.hideNameplate()
		} else if g.sel >= 0 {
			g.placeNameplate()
		}
	case !g.panning && !g.orbiting:
		g.halt()
		g.idleAfter(gibIdle - time.Since(g.lastAct))
	}
}

func (g *gibson) idleAfter(d time.Duration) {
	g.idleGen++
	gen := g.idleGen
	g.after(d, func() {
		if gen == g.idleGen && g.isOpen() && !g.busy() && !g.hidden {
			g.startIdle()
		}
	})
}

func (g *gibson) setVisible(visible bool) {
	g.hidden = !visible
	if !g.isOpen() {
		return
	}
	if g.hidden {
		g.take(nil)
	} else if !g.busy() {
		g.drive()
	}
}

func (g *gibson) legAt(c float64) (tgt, orb orbit) {
	if c < g.legB.c0 {
		return g.legA.at(c)
	}
	return g.legB.at(c)
}

func (g *gibson) startIdle() {
	g.idle = true
	g.hideNameplate()
	g.setClock(0)
	g.legA = holdLeg(g.orb)
	g.legB = g.driftLeg(0, g.tgt, g.orb)
	g.play()
	g.atClock(gibDwell().Seconds(), g.dwellOver)
}

func (g *gibson) catch(c float64) {
	g.tgt, g.orb = g.legAt(c)
	g.cam = g.orb.toPose()
	g.idle, g.catching = false, false
	g.legB = holdLeg(g.orb)
	u := map[string]float64{}
	g.legB.uniforms("b", u)
	g.scene.SetUniforms(u)
	g.placeNameplate()
	then := g.onCatch
	g.onCatch = nil
	for _, fn := range then {
		fn()
	}
	if g.isOpen() && !g.busy() && !g.hidden {
		g.drive()
	}
}

func (g *gibson) play() {
	u := map[string]float64{caution.URate: 1}
	g.legA.uniforms("a", u)
	g.legB.uniforms("b", u)
	g.scene.SetUniforms(u)
}

func (g *gibson) follow(l leg) {
	g.legA, g.legB = g.legB, l
	g.play()
}

func (g *gibson) atClock(c float64, fn func(now, c float64)) {
	gen := g.idleGen
	g.readClock(func(now float64) {
		if gen != g.idleGen || !g.idle {
			return
		}
		early := time.Duration((c-now)*float64(time.Second)) - legLead
		if early <= clockNear {
			fn(now, c)
			return
		}
		g.after(early, func() {
			if gen == g.idleGen && g.idle {
				g.atClock(c, fn)
			}
		})
	})
}

func gibDwell() time.Duration {
	return time.Duration(5000+rand.Intn(4500)) * time.Millisecond
}

func (g *gibson) driftLeg(c float64, tgt, orb orbit) leg {
	l := legFrom(c, tgt, orb)
	home := g.vantage(0)
	l.val[camTX].ease(home.tx, driftLag)
	l.val[camTY].ease(home.ty, driftLag)
	l.val[camTZ].ease(home.tz, driftLag)
	l.val[camDist].ease(home.dist, driftLag)
	l.val[camEL].ease(home.el, driftLag)
	l.val[camAZ].cruise(orbitSpin/stepEvery.Seconds(), driftLag)
	return l
}

func (g *gibson) dwellOver(now, c float64) {
	if c > clockLimit {
		back := c - 1
		g.setClock(now - back)
		g.legB.c0 -= back
		c = 1
	}
	tgt, orb := g.legAt(c)
	if g.gridG >= 3 && rand.Float64() < streetOdds {
		g.beginStreetRun(c, tgt, orb)
		return
	}
	g.follow(g.driftLeg(c, tgt, orb))
	g.atClock(g.legB.c0+gibDwell().Seconds(), g.dwellOver)
}

func (g *gibson) beginStreetRun(c float64, tgt, orb orbit) {
	half := float64(g.gridG)*gibCell*0.5 + gibCell*1.3
	g.st = street{
		half:  half,
		legs:  2 + rand.Intn(2),
		speed: 2 * half / (9 + rand.Float64()*4),
	}
	lanes := g.lanes()
	axis := rand.Intn(2)
	lane := lanes[rand.Intn(len(lanes))]
	x, z := tgt.tx, tgt.tz
	along := x
	if axis == 1 {
		x, along = lane, z
	} else {
		z = lane
	}
	dir, ok := g.pickDir(along)
	if !ok {
		dir = 1
	}
	g.streetLeg(c, tgt, orb, x, z, axis, dir)
}

func (g *gibson) streetLeg(c float64, tgt, orb orbit, x, z float64, axis int, dir float64) {
	st := &g.st
	st.axis, st.dir = axis, dir
	st.lane, st.from = z, x
	if axis == 1 {
		st.lane, st.from = x, z
	}
	end, ok := g.laneAhead(st.from, dir)
	st.end, st.atExit = end, !ok
	g.follow(g.streetCam(c, tgt, orb, 1.35, clampF(gibCell*2.0, 6.5, 12.0), 0.085))
	g.atClock(g.legB.c0+math.Abs(st.end-st.from)/st.speed, g.streetTurn)
}

func (g *gibson) streetCam(c float64, tgt, orb orbit, ty, dist, el float64) leg {
	st := &g.st
	l := legFrom(c, tgt, orb)
	along, across := camTX, camTZ
	if st.axis == 1 {
		along, across = camTZ, camTX
	}
	l.val[across].ease(st.lane, turnLag)
	l.val[along].chase(st.from, st.speed*st.dir, chaseLag)
	l.val[camTY].ease(ty, turnLag)
	l.val[camDist].ease(dist, turnLag)
	l.val[camEL].ease(el, turnLag)
	az := &l.val[camAZ]
	az.ease(az.tgt+wrapAngle(g.streetAz()-az.tgt), turnLag)
	return l
}

func (g *gibson) streetTurn(_, c float64) {
	st := &g.st
	tgt, orb := g.legAt(c)
	x, z := st.end, st.lane
	if st.axis == 1 {
		x, z = st.lane, st.end
	}
	axis := 1 - st.axis
	along := x
	if axis == 1 {
		along = z
	}
	dir, ok := g.pickDir(along)
	if st.legs <= 1 || st.atExit || !ok {
		g.streetExit(c, tgt, orb)
		return
	}
	st.legs--
	g.streetLeg(c, tgt, orb, x, z, axis, dir)
}

func (g *gibson) streetExit(c float64, tgt, orb orbit) {
	const top, near = 0.52, 0.47
	g.st.from = g.st.end
	g.follow(g.streetCam(c, tgt, orb, 2.0, g.orbitR()*1.1, top))
	climb := 0.0
	if tgt.el < near {
		climb = turnLag * math.Log((top-tgt.el)/(top-near))
	}
	g.atClock(g.legB.c0+climb, g.resumeDrift)
}

func (g *gibson) resumeDrift(_, c float64) {
	tgt, orb := g.legAt(c)
	g.follow(g.driftLeg(c, tgt, orb))
	g.atClock(g.legB.c0+gibDwell().Seconds(), g.dwellOver)
}

func (g *gibson) streetAz() float64 {
	if g.st.axis == 1 {
		if g.st.dir > 0 {
			return math.Pi
		}
		return 0
	}
	if g.st.dir > 0 {
		return -math.Pi / 2
	}
	return math.Pi / 2
}

func (g *gibson) lanes() []float64 {
	G := g.gridG
	out := make([]float64, 0, G-1)
	for j := 1; j < G; j++ {
		out = append(out, (float64(j)-float64(G)*0.5)*gibCell)
	}
	return out
}

func (g *gibson) laneAhead(pos, dir float64) (end float64, ok bool) {
	lead := gibCell * 0.5
	best, found := 0.0, false
	for _, lc := range g.lanes() {
		d := (lc - pos) * dir
		if d >= lead && (!found || d > (best-pos)*dir) {
			best, found = lc, true
		}
	}
	if !found {
		return g.st.half * dir, false
	}
	return best, true
}

func (g *gibson) pickDir(pos float64) (float64, bool) {
	var ok []float64
	for _, d := range []float64{1, -1} {
		if _, has := g.laneAhead(pos, d); has {
			ok = append(ok, d)
		}
	}
	if len(ok) == 0 {
		return 0, false
	}
	return ok[rand.Intn(len(ok))], true
}
