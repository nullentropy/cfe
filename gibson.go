package main

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"cfe/sound"

	caution "github.com/nullentropy/caution"
)

type vec3 [3]float64

func add(a, b vec3) vec3           { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func sub(a, b vec3) vec3           { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func scale(a vec3, s float64) vec3 { return vec3{a[0] * s, a[1] * s, a[2] * s} }
func dot(a, b vec3) float64        { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func cross(a, b vec3) vec3 {
	return vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func norm(a vec3) vec3 {
	l := math.Sqrt(dot(a, a))
	if l == 0 {
		return a
	}
	return scale(a, 1/l)
}

const (
	kindFile   = 0
	kindDir    = 1
	kindLink   = 2
	kindPortal = 3

	gibCell     = 4.0
	towerMaxHW  = 1.15
	towerMaxHH  = 3.3
	gibFocal    = 1.55
	gibMaxTow   = 63
	gibHudTop   = titlebarH
	gibHudBot   = 84.0
	gibSlack    = 24.0
	gibDblMs    = 450 * time.Millisecond
	overlayFade = 200 * time.Millisecond

	entryDefault = 0 // swoop in from a high far vantage
	entryDive    = 1 // emerge low from a jack-in, then rise to survey
	entryUp      = 2 // descend into the parent from directly overhead

	gibMinDist = 3.0
	gibMaxDist = 120.0
	gibMinEl   = 0.06
	gibMaxEl   = 1.45
)

type pose struct {
	px, py, pz float64
	yaw, pitch float64
}

type orbit struct {
	tx, ty, tz float64
	dist       float64
	az, el     float64
}

func (o orbit) toPose() pose {
	ce := math.Cos(o.el)
	dir := vec3{ce * math.Sin(o.az), math.Sin(o.el), ce * math.Cos(o.az)}
	return pose{
		px: o.tx + o.dist*dir[0], py: o.ty + o.dist*dir[1], pz: o.tz + o.dist*dir[2],
		yaw: o.az + math.Pi, pitch: -o.el,
	}
}

func (o *orbit) clamp() {
	o.dist = clampF(o.dist, gibMinDist, gibMaxDist)
	o.el = clampF(o.el, gibMinEl, gibMaxEl)
}

func lerpOrbit(a, b orbit, t float64) orbit {
	return orbit{
		tx:   a.tx + (b.tx-a.tx)*t,
		ty:   a.ty + (b.ty-a.ty)*t,
		tz:   a.tz + (b.tz-a.tz)*t,
		dist: a.dist + (b.dist-a.dist)*t,
		az:   a.az + wrapAngle(b.az-a.az)*t,
		el:   a.el + (b.el-a.el)*t,
	}
}

func wrapAngle(d float64) float64 {
	for d > math.Pi {
		d -= 2 * math.Pi
	}
	for d <= -math.Pi {
		d += 2 * math.Pi
	}
	return d
}

type tower struct {
	ent    entry
	name   string
	kind   int
	cx, cz float64
	hw     float64
	hh     float64
}

type gibsonDeps struct {
	s          *caution.Session
	post       func(func())
	done       <-chan struct{}
	setClock   func(seconds float64)
	readClock  func(fn func(seconds float64))
	root       *caution.PanelNode
	app        *caution.DockNode
	open       func(path string, done func(error))
	view       func(dir string, e entry, hex bool)
	cur        func() string
	ents       func() []entry
	theme      func() string
	onTarget   func(name string)
	crt        func() crtMode
	cmd        func(line string)
	fullscreen func() bool
	soundOn    func() bool
}

type gibson struct {
	gibsonDeps

	overlay *caution.PanelNode
	scene   *caution.ShaderNode
	glass   *caution.GlassNode
	topRow  *caution.StackNode
	nameLbl *caution.LabelNode
	sector  *caution.LabelNode
	counts  *caution.LabelNode
	targetL *caution.LabelNode

	dir    string
	towers []tower
	gridG  int
	total  int

	// orb is the live camera, tgt is where input steers it
	orb, tgt   orbit
	cam        pose
	sel        int
	lastPick   int
	lastPickAt time.Time

	panning, orbiting bool
	dragX, dragY      float64
	dragMoved         bool

	crtCurve float64

	diving     bool
	waiting    bool
	loadGen    int
	tweenGen   int
	lastAct    time.Time
	entryStyle int

	cmdField  *caution.TextFieldNode
	findLbl   *caution.LabelNode
	searchOn  bool
	findQuery string
	matches   []int
	matchIdx  int

	idle       bool
	catching   bool
	onCatch    []func()
	idleGen    int
	legA, legB leg
	st         street
	hidden     bool
	stopStep   chan struct{}

	w, h float64
}

func newGibson(d gibsonDeps) *gibson {
	if d.s != nil {
		d.post, d.done = d.s.Update, d.s.Done()
	}
	g := &gibson{gibsonDeps: d, sel: -1, lastPick: -1, orb: orbit{az: 0.7}}
	if g.readClock == nil {
		g.setClock = func(seconds float64) { g.scene.SetClock(seconds) }
		g.readClock = func(fn func(seconds float64)) { g.scene.Clock(fn) }
	}
	return g
}

func (g *gibson) isOpen() bool { return g.overlay != nil }

func (g *gibson) busy() bool { return g.diving || g.waiting }

func (g *gibson) toggle() {
	if g.isOpen() {
		g.exit()
	} else {
		g.enter()
	}
}

// chromeAnchor insets the top HUD past the traffic lights under custom chrome,
// unless fullscreen
func (g *gibson) chromeAnchor() caution.A {
	left := 14 + lightsInset(g.fullscreen != nil && g.fullscreen())
	return caution.A{Left: caution.Px(left), Right: caution.Px(14), Top: caution.Px(0), Bottom: caution.Px(0)}
}

func (g *gibson) applyChrome() {
	if g.topRow != nil {
		g.topRow.Anchor(g.chromeAnchor())
	}
}

// sceneDims pins the interactive size from the viewport rather than filling,
// because glass picks are glass-relative
func (g *gibson) sceneDims() (w, h float64) {
	vw, vh := g.s.Viewport()
	if vw < 100 || vh < 100 {
		vw, vh = 1280, 820
	}
	return vw, math.Max(200, vh-gibHudTop-gibHudBot-gibSlack)
}

func (g *gibson) vantage(az float64) orbit {
	return orbit{tx: 0, ty: 2.0, tz: 0, dist: g.orbitR() * 1.7, az: az, el: 0.52}
}

func (g *gibson) farVantage(az float64) orbit {
	return orbit{tx: 0, ty: 2.0, tz: 0, dist: g.orbitR() * 3.1, az: az, el: 0.85}
}

func (g *gibson) enter() {
	if g.isOpen() {
		return
	}
	g.w, g.h = g.sceneDims()
	g.lastAct = time.Now()
	g.entryStyle = entryDefault

	g.glass = caution.Glass().Frame(0, gibHudTop, g.w, g.h)
	g.glass.OnPick(func(x, y float64, _ caution.Node) { g.onLeftDown(x, y) })
	g.glass.OnDragTo(func(x, y float64) { g.onPan(x, y) })
	g.glass.OnDrop(func(x, y float64) { g.onLeftUp(x, y) })
	g.glass.OnWheel(func(x, y, dx, dy float64) { g.onZoom(x, y, dy) })
	g.glass.OnRightPick(func(x, y float64) { g.onRightDown(x, y) })
	g.glass.OnRightDragTo(func(x, y float64) { g.onOrbit(x, y) })
	g.glass.OnRightDrop(func(x, y float64) { g.take(func() { g.orbiting = false }) })

	g.nameLbl = caution.Label("").Mono().FontSize(11).Weight(700).Color("$accent").
		Frame(-500, -50, 280, 16)
	g.sector = caution.Label("").Mono().FontSize(12).Color("$ink").Grow(1)
	g.counts = caution.Label("").Mono().FontSize(10).Color("$inkFaint")
	g.targetL = caution.Label("NO TARGET").Mono().FontSize(12).Weight(700).Color("$accent")

	g.topRow = caution.HStack().Gap(12).Align("center").Anchor(g.chromeAnchor()).Kids(
		caution.Label("THE GIBSON //").Mono().FontSize(14).Weight(700).Color("$accent"),
		g.sector,
		g.counts,
		caution.Button("UP").OnClick(g.goUp),
		caution.Button("SURFACE").Primary().OnClick(func() { g.exit() }))
	hairline := func(edge caution.A) *caution.PanelNode {
		edge.Left, edge.Right = caution.Px(0), caution.Px(0)
		return caution.Panel().Bg("$edgeSoft").Height(1).Anchor(edge)
	}
	topHud := caution.Panel().Bg("$titlebar").Height(gibHudTop).WindowDrag().
		Anchor(caution.A{Left: caution.Px(0), Top: caution.Px(0), Right: caution.Px(0)}).
		Kids(hairline(caution.A{Bottom: caution.Px(0)}), g.topRow)
	g.cmdField = caution.TextField("").Mono().FontSize(12).Grow(1).
		Placeholder("type a name to search · next · prev · clear · cd <dir> · up · surface")
	g.cmdField.OnCommit(func(v string) {
		v = strings.TrimSpace(v)
		g.cmdField.ClearValue()
		if v != "" {
			g.runGibCmd(v)
		}
	})
	g.findLbl = caution.Label("").Mono().FontSize(10).Weight(700).Color("$accent")

	botHud := caution.Panel().Bg("$titlebar").Height(gibHudBot).
		Anchor(caution.A{Left: caution.Px(0), Bottom: caution.Px(0), Right: caution.Px(0)}).
		Kids(hairline(caution.A{Top: caution.Px(0)}), caution.VStack().Pad(10).Gap(6).Align("stretch").Anchor(caution.A{
			Left: caution.Px(14), Right: caution.Px(14), Top: caution.Px(0), Bottom: caution.Px(0)}).Kids(
			caution.HStack().Gap(8).Align("center").Kids(
				caution.Label("FIND>").Mono().FontSize(12).Weight(700).Color("$accent"),
				g.cmdField,
				g.findLbl),
			caution.HStack().Gap(12).Align("center").Kids(
				g.targetL,
				caution.Panel().Grow(1),
				caution.Label("DRAG PAN · SCROLL ZOOM · RIGHT-DRAG ORBIT · CLICK TARGETS · 2×CLICK JACKS IN").
					Mono().FontSize(9).Color("$inkFaint"))))

	g.overlay = caution.Panel().Bg("#000000").Anchor(fullA(0)).
		Kids(g.glass, topHud, botHud, g.nameLbl)
	g.coverApp()
	g.root.Add(g.overlay)
	g.applyCrt(g.crt())
	g.load()

	if g.soundOn != nil && g.soundOn() {
		g.s.Loop(sound.Ambient())
	}
}

func (g *gibson) coverApp() {
	overlay := g.overlay
	g.after(overlayFade, func() {
		if g.overlay == overlay {
			g.app.Hidden(true)
		}
	})
}

func (g *gibson) uncoverApp() { g.app.Hidden(false) }

func (g *gibson) camGroundAxes() (rx, rz, fx, fz float64) {
	sa, ca := math.Sin(g.orb.az), math.Cos(g.orb.az)
	fx, fz = -sa, -ca
	rx, rz = -ca, sa
	return
}

func (g *gibson) exit() {
	if !g.isOpen() {
		return
	}
	if g.soundOn != nil && g.soundOn() {
		g.s.Stop(sound.Ambient())
	}
	g.halt()
	g.idleGen++
	g.tweenGen++
	g.loadGen++
	g.uncoverApp()
	g.overlay.Remove()
	g.overlay, g.scene, g.glass, g.nameLbl = nil, nil, nil, nil
	g.diving, g.waiting, g.panning, g.orbiting = false, false, false, false
	g.idle, g.catching, g.onCatch = false, false, nil
}

func (g *gibson) load() {
	if !g.isOpen() {
		return
	}
	g.loadGen++
	gen := g.loadGen
	g.tweenGen++
	g.diving, g.waiting = false, true
	g.halt()
	if g.scene != nil {
		g.take(nil)
		g.scene.SetUniform("u_dive", 1)
	}
	g.hideNameplate()
	dir := g.cur()
	c := layoutCity(dir != "/", g.ents())
	go func() {
		c.glyphs, c.off, c.length = packTowerText(dir, c.towers)
		g.post(func() {
			g.take(func() {
				if gen == g.loadGen && g.isOpen() {
					g.install(dir, c)
				}
			})
		})
	}()
}

func (g *gibson) install(dir string, c city) {
	g.dir, g.towers, g.gridG, g.total = dir, c.towers, c.grid, c.total
	g.searchOn, g.findQuery, g.matches, g.matchIdx = false, "", nil, 0
	g.sel, g.lastPick = -1, -1
	g.waiting = false

	az := g.orb.az
	var start orbit
	switch g.entryStyle {
	case entryDive:
		start = orbit{tx: 0, ty: 1.5, tz: 0, dist: g.orbitR() * 0.6, az: az, el: 0.16}
	case entryUp:
		start = orbit{tx: 0, ty: 2.0, tz: 0, dist: g.orbitR() * 1.7, az: az, el: gibMaxEl}
	default:
		start = g.farVantage(az)
	}
	g.entryStyle = entryDefault
	start.clamp()
	g.orb, g.tgt = start, start
	g.cam = g.orb.toPose()
	g.legA, g.legB = holdLeg(g.orb), holdLeg(g.orb)
	if g.scene == nil {
		g.scene = caution.Shader(caution.FX{Frag: sceneFrag, Animate: true, Uniforms: g.uniforms(), Arrays: c.arrays()}).
			Frame(0, gibHudTop, g.w, g.h)
		g.overlay.Insert(0, g.scene)
	} else {
		g.scene.SetUniforms(g.uniforms())
		for name, values := range c.arrays() {
			g.scene.SetArray(name, values)
		}
	}
	g.scene.SetUniform("u_dive", 1)
	g.refreshHud()
	g.tweenOrbit(g.vantage(az), 1, 0, 900*time.Millisecond, nil)
}

func (g *gibson) relayout() {
	if !g.isOpen() {
		return
	}
	g.w, g.h = g.sceneDims()
	if g.scene != nil {
		g.scene.Frame(0, gibHudTop, g.w, g.h)
	}
	g.glass.Frame(0, gibHudTop, g.w, g.h)
	g.placeNameplate()
}

func (g *gibson) applyCrt(m crtMode) {
	g.crtCurve = m.curve()
	if g.isOpen() {
		m.apply(g.overlay)
	}
}

func (g *gibson) barrelFwd(px, py float64) (float64, float64) {
	if g.crtCurve == 0 {
		return px, py
	}
	cx, cy := px/g.w*2-1, py/g.h*2-1
	k := 1 + g.crtCurve*(cx*cx+cy*cy)
	cx, cy = cx*k, cy*k
	return (cx + 1) * 0.5 * g.w, (cy + 1) * 0.5 * g.h
}

// barrelInv is the first-order inverse of the barrel warp, accurate to O(curve^2)
func (g *gibson) barrelInv(px, py float64) (float64, float64) {
	if g.crtCurve == 0 {
		return px, py
	}
	cx, cy := px/g.w*2-1, py/g.h*2-1
	k := 1 - g.crtCurve*(cx*cx+cy*cy)
	cx, cy = cx*k, cy*k
	return (cx + 1) * 0.5 * g.w, (cy + 1) * 0.5 * g.h
}

func (g *gibson) setTint(theme string) {
	if g.scene != nil {
		g.scene.SetUniforms(accentRGB(theme))
	}
}

func (g *gibson) refreshHud() {
	g.sector.SetText("SECTOR: " + strings.ToUpper(g.dir))
	n := len(g.towers)
	if g.hasPortal() {
		n--
	}
	c := fmt.Sprintf("%d NODES", n)
	if g.total > n {
		c = fmt.Sprintf("TOP %d OF %d BY MASS", n, g.total)
	}
	g.counts.SetText(c)
	g.targetL.SetText("NO TARGET")
	if g.findLbl != nil {
		g.findLbl.SetText("")
	}
}

func (g *gibson) hasPortal() bool { return g.dir != "/" }

func (g *gibson) goUp() {
	if !g.busy() {
		g.open(filepath.Dir(g.dir), nil)
	}
}

type city struct {
	towers              []tower
	grid                int
	total               int
	glyphs, off, length []float32
}

func (c city) arrays() map[string][]float32 {
	n := len(c.towers)
	h, w, k := make([]float32, n), make([]float32, n), make([]float32, n)
	for i, t := range c.towers {
		h[i], w[i], k[i] = float32(t.hh), float32(t.hw), float32(t.kind)
	}
	return map[string][]float32{"H": h, "W": w, "K": k, "TO": c.off, "TL": c.length, "TXT": c.glyphs}
}

func layoutCity(portal bool, ents []entry) city {
	var dirs, files []entry
	for _, e := range ents {
		switch {
		case e.name == "..":
		case e.dir:
			dirs = append(dirs, e)
		default:
			files = append(files, e)
		}
	}
	c := city{total: len(dirs) + len(files)}
	sort.SliceStable(files, func(i, j int) bool { return files[i].size > files[j].size })
	picked := append(dirs, files...)
	if len(picked) > gibMaxTow {
		picked = picked[:gibMaxTow]
	}

	var maxSz int64 = 1
	for _, e := range picked {
		if !e.dir && e.size > maxSz {
			maxSz = e.size
		}
	}

	n := len(picked)
	if portal {
		n++
	}
	c.grid = max(int(math.Ceil(math.Sqrt(float64(n)))), 1)

	slot := func(i int) (cx, cz float64) {
		col, row := i%c.grid, i/c.grid
		return (float64(col) + 0.5 - float64(c.grid)*0.5) * gibCell,
			(float64(row) + 0.5 - float64(c.grid)*0.5) * gibCell
	}

	portalSlot := -1
	if portal {
		portalSlot = min((c.grid/2)*c.grid+c.grid/2, n-1)
	}
	c.towers = make([]tower, n)
	ei := 0
	for i := 0; i < n; i++ {
		cx, cz := slot(i)
		if i == portalSlot {
			c.towers[i] = tower{name: "..", kind: kindPortal, cx: cx, cz: cz, hw: 0.45, hh: towerMaxHH}
			continue
		}
		e := picked[ei]
		ei++
		t := tower{ent: e, name: e.name, cx: cx, cz: cz}
		switch {
		case e.dir:
			t.kind, t.hw, t.hh = kindDir, towerMaxHW, 2.5
		case e.link:
			t.kind, t.hw, t.hh = kindLink, 0.55, 0.9
		default:
			nrm := math.Log1p(float64(e.size)) / math.Log1p(float64(maxSz))
			t.kind, t.hw, t.hh = kindFile, 0.55+0.5*nrm, 0.45+2.1*nrm
		}
		c.towers[i] = t
	}
	return c
}

func (g *gibson) orbitR() float64 { return float64(g.gridG)*3.0 + 7.0 }

func (g *gibson) uniforms() map[string]float64 {
	u := accentRGB(g.theme())
	u[caution.UFPS] = sceneFPS
	u[caution.URate] = 0
	g.legA.uniforms("a", u)
	g.legB.uniforms("b", u)
	u["u_grid"] = float64(g.gridG)
	u["u_sel"] = float64(g.sel)
	u["u_dive"] = 0
	u["u_find"] = 0
	if g.searchOn {
		u["u_find"] = 1
	}
	for k, v := range matchUniforms(g.matches) {
		u[k] = v
	}
	return u
}

const matchBits = 24

func matchUniforms(matches []int) map[string]float64 {
	var w [(gibMaxTow + matchBits) / matchBits]uint32
	for _, i := range matches {
		w[i/matchBits] |= 1 << (i % matchBits)
	}
	return map[string]float64{"u_m0": float64(w[0]), "u_m1": float64(w[1]), "u_m2": float64(w[2])}
}

func (g *gibson) pushCam(fade float64) {
	u := map[string]float64{"u_dive": fade}
	for i, v := range g.orb.vals() {
		u["u_bp"+strconv.Itoa(i)] = v
	}
	g.scene.SetUniforms(u)
}

func (g *gibson) tweenOrbit(to orbit, fadeFrom, fadeTo float64, dur time.Duration, then func()) {
	g.halt()
	g.tweenGen++
	gen := g.tweenGen
	g.diving = true
	g.take(func() {
		if gen == g.tweenGen {
			go g.tween(gen, g.orb, to, fadeFrom, fadeTo, dur, then)
		}
	})
}

func (g *gibson) tween(gen int, from, to orbit, fadeFrom, fadeTo float64, dur time.Duration, then func()) {
	steps := max(1, int(dur/(16*time.Millisecond)))
	for i := 1; i <= steps; i++ {
		select {
		case <-g.done:
			return
		case <-time.After(16 * time.Millisecond):
		}
		t := float64(i) / float64(steps)
		t = t * t * (3 - 2*t)
		g.post(func() {
			if gen != g.tweenGen || !g.isOpen() {
				return
			}
			g.orb = lerpOrbit(from, to, t)
			g.cam = g.orb.toPose()
			g.pushCam(fadeFrom + (fadeTo-fadeFrom)*t)
		})
	}
	g.post(func() {
		if gen != g.tweenGen {
			return
		}
		g.orb, g.tgt = to, to
		g.cam = g.orb.toPose()
		g.diving = false
		g.lastAct = time.Now()
		if !g.isOpen() {
			return
		}
		if then != nil {
			then()
		}
		if !g.busy() {
			g.drive()
		}
	})
}

var sceneFrag = sceneSource()

func sceneSource() string {
	ftN, ftS := glslUints(fontBits[:])
	return fmt.Sprintf(`
const float LENS = %.6f;
const float MAXHW = %.4f;
const float MAXHH = %.4f;
const uint FONT[%d] = uint[%d](%s);

float hash21(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453123); }

vec2 cellCenter(int i) {
  int g = int(u_grid);
  int col = i - (i / g) * g;
  int row = i / g;
  return (vec2(float(col), float(row)) + 0.5 - u_grid * 0.5) * 4.0;
}

// towerChar is char k of tower i's crawl (0 = space), wrapping over its text
int towerChar(int i, int k) {
  int len = int(TL(i));
  if (len <= 0) return 0;
  k = k %% len;
  if (k < 0) k += len;
  return int(TXT(int(TO(i)) + k));
}

float glide(float p, float v, float b, float c, float k, float t, float le) {
  return p + v * t + b * exp(-t / k) + c * le;
}

bool matchBit(int i) {
  float w = (i < 24) ? u_m0 : ((i < 48) ? u_m1 : u_m2);
  return ((int(w) >> (i %% 24)) & 1) == 1;
}

// fontPix samples the baked 7x13 font: bit = row*7+col, 3 uints per glyph
bool fontPix(int ch, int px, int py) {
  int bit = py * 7 + px;
  return ((FONT[ch * 3 + bit / 32] >> uint(bit %% 32)) & 1u) != 0u;
}

vec4 shadeTower(int i, vec3 p, vec3 tint) {
  vec2 c = cellCenter(i);
  vec2 l = p.xz - c;
  float hh = H(i);
  float hw = W(i);
  float kind = K(i);
  vec3 base = tint;
  if (kind > 2.5)      base = vec3(0.98, 0.98, 0.98);
  else if (kind > 1.5) base = mix(tint, tint.gbr, 0.55);
  else if (kind < 0.5) base = mix(tint, vec3(0.80, 0.80, 0.80), 0.30);
  if (kind < 0.5) base *= 0.78; // files dimmer than dirs: sealed data vs an enterable node

  bool hit = matchBit(i);
  float matched = (u_find > 0.5 && hit) ? 1.0 : 0.0;
  float ghost   = (u_find > 0.5 && !hit && kind < 2.5) ? 1.0 : 0.0;
  base *= mix(1.0, 0.12, ghost);
  float mglow = matched * (0.30 + 0.18 * sin(u_time * 3.0));

  float selGlow = 0.0;
  if (float(i) == u_sel) {
    selGlow = 0.45 + 0.25 * sin(u_time * 4.0);
    float spz = fract(u_time * 0.9) * 2.0 * hh;
    selGlow += 0.8 * exp(-10.0 * abs(p.y - spz) / max(hh, 0.5));
  }

  if (p.y >= 2.0 * hh - 0.02) {
    // roofs read the kind from the top-down camera: dir = lit pad with a center
    // cross, file = dim sealed lid, link/portal = plain cap
    vec2 rl = l / max(hw, 0.001);
    float roofLit = 0.5;
    if (kind > 0.5 && kind < 1.5) {
      float cross = max(smoothstep(0.11, 0.0, abs(rl.x)), smoothstep(0.11, 0.0, abs(rl.y)));
      roofLit = 0.74 + 0.34 * cross;
    } else if (kind < 0.5) {
      roofLit = 0.28;
    }
    return vec4(base * (roofLit + selGlow) + tint * mglow, 0.6 * mix(1.0, 0.5, ghost));
  }

  // fu flips sign per face so the text reads forward on all four sides, not mirrored
  int faceId = (abs(l.x) > abs(l.y)) ? (l.x > 0.0 ? 0 : 1) : (l.y > 0.0 ? 2 : 3);
  float fu = (faceId == 0) ? -l.y : (faceId == 1) ? l.y : (faceId == 2) ? l.x : -l.x;

  float eu = hw - abs(fu);
  float ev = min(p.y, 2.0 * hh - p.y);
  float edge = smoothstep(0.10, 0.02, min(eu, ev));

  float sfu = fu + hw;
  int cols = max(int(floor(2.0 * hw / 0.16)), 1);
  int ccol = int(floor(sfu / 0.16));
  float scr = u_time * (0.35 + 0.6 * hash21(vec2(float(i), 51.0)));
  float vv = (2.0 * hh - p.y) / 0.26 + scr;
  int crow = int(floor(vv));
  int ch = towerChar(i, crow * cols + ccol + faceId * 29);
  bool lit = false;
  if (ch > 0 && ch * 3 < FONT.length()) { // 0 = space; icons live past ASCII
    int px = int(fract(sfu / 0.16) * 8.0);
    int py = int(fract(vv) * 14.0);
    lit = px < 7 && py < 13 && fontPix(ch, px, py);
  }

  float tph = hash21(vec2(float(i), 3.7));
  float gate = step(0.72, hash21(vec2(float(i) * 1.3, floor(u_time * 0.25))));
  float pz2 = fract(u_time * (0.25 + 0.35 * tph)) * 2.0 * hh;
  float pulse = gate * exp(-10.0 * abs(p.y - pz2) / max(hh, 0.5));
  if (kind > 2.5) pulse = max(pulse, 0.5 * smoothstep(0.75, 1.0, fract(p.y * 0.7 - u_time * 0.5)));

  vec3 col3 = base * 0.22;
  float a = 0.22;
  col3 = mix(col3, base * 1.30, edge);
  a = max(a, edge * 0.85);
  if (lit) {
    col3 = base * 1.55 + vec3(0.16, 0.16, 0.16) * (1.0 - ghost);
    a = mix(0.92, 0.40, ghost);
  }
  col3 += tint * (selGlow + 0.8 * pulse) + tint * mglow;
  a = min(0.98, a + 0.3 * pulse + 0.3 * selGlow + 0.25 * matched);
  a *= mix(1.0, 0.5, ghost);           // ghosts go see-through so matches show
  return vec4(col3, a);
}

// pcbFloor draws the circuit-board ground. Each trace's presence is hashed from
// the shared edge's MIDPOINT, so both cells agree and traces always connect (no
// floating dashes). fine fades small features toward the horizon to kill moire.
vec3 pcbFloor(vec2 xz, vec3 tint, float fine) {
  vec3 colf = tint * 0.016;
  vec2 p = xz * 1.7;
  vec2 n = floor(p + 0.5);
  vec2 d = p - n;

  float eE = step(0.5, hash21(n + vec2(0.5, 0.0)));
  float eW = step(0.5, hash21(n + vec2(-0.5, 0.0)));
  float eN = step(0.5, hash21(n + vec2(0.0, 0.5)));
  float eS = step(0.5, hash21(n + vec2(0.0, -0.5)));

  float tw = 0.055;
  float hy = smoothstep(tw, tw * 0.35, abs(d.y));
  float hx = smoothstep(tw, tw * 0.35, abs(d.x));
  float tE = eE * hy * step(0.0, d.x);
  float tW = eW * hy * step(0.0, -d.x);
  float tN = eN * hx * step(0.0, d.y);
  float tS = eS * hx * step(0.0, -d.y);
  float trace = max(max(tE, tW), max(tN, tS));
  colf += tint * 0.24 * trace * fine;

  float deg = eE + eW + eN + eS;
  float dn = length(d);
  if (deg > 0.5) {
    float pad = smoothstep(0.19, 0.12, dn) * smoothstep(0.05, 0.10, dn);
    float via = (deg > 2.5 || hash21(n + 3.1) > 0.72) ? smoothstep(0.065, 0.03, dn) : 0.0;
    colf += tint * (0.35 * pad + 0.8 * via) * fine;
  }

  // packet phase comes from global position, so dashes cross nodes without a seam
  float spd = 0.7;
  float pkE = tE * smoothstep(0.86, 0.99, fract(p.x * 0.5 - u_time * spd + hash21(n + 9.0)));
  float pkN = tN * smoothstep(0.86, 0.99, fract(p.y * 0.5 - u_time * spd + hash21(n + 13.0)));
  colf += (tint * 0.6 + vec3(0.4, 0.4, 0.4)) * (pkE + pkN) * fine;

  vec2 qq = xz / 4.0 + u_grid * 0.5;
  vec2 cf = fract(qq);
  vec2 lb = (cf - 0.5) * 4.0;
  float bus = smoothstep(0.09, 0.0, min(2.0 - abs(lb.x), 2.0 - abs(lb.y)));
  colf += tint * 0.30 * bus;
  return colf;
}

vec2 slab(vec3 lo, vec3 hi, vec3 ro, vec3 ird) {
  vec3 ta = (lo - ro) * ird;
  vec3 tb = (hi - ro) * ird;
  vec3 tn = min(ta, tb);
  vec3 tf = max(ta, tb);
  return vec2(max(max(tn.x, tn.y), tn.z), min(min(tf.x, tf.y), tf.z));
}

bool misses(vec2 s, float limit) { return s.x > s.y || s.y <= 0.0 || s.x >= limit; }

vec4 effect(vec2 uv) {
  vec2 sc = uv * 2.0 - 1.0;
  sc.x *= u_res.x / u_res.y;
  sc.y = -sc.y;
%s  float ce = cos(o5);
  vec3 away = vec3(ce * sin(o4), sin(o5), ce * cos(o4));
  vec3 ro = vec3(o0, o1, o2) + o3 * away;
  vec3 fwd = -away;
  vec3 rgt = normalize(cross(fwd, vec3(0.0, 1.0, 0.0)));
  vec3 up = cross(rgt, fwd);
  vec3 rd = normalize(fwd * 1.55 + rgt * sc.x + up * sc.y);
  vec3 tint = vec3(u_cr, u_cg, u_cb);
  vec3 tint2 = vec3(u_cr2, u_cg2, u_cb2); // floor tint; == tint unless the theme sets accent2

  vec3 rdn = rd;
  if (abs(rdn.x) < 1e-6) rdn.x = 1e-6;
  if (abs(rdn.y) < 1e-6) rdn.y = 1e-6;
  if (abs(rdn.z) < 1e-6) rdn.z = 1e-6;
  vec3 ird = 1.0 / rdn;

  // track the 4 nearest tower hits (insertion sort) to composite as front-to-back glass
  float t0 = 1e9; float t1w = 1e9; float t2w = 1e9; float t3 = 1e9;
  int i0 = -1; int i1 = -1; int i2 = -1; int i3 = -1;
  int n = int(H_n);
  int g = int(u_grid);
  float side = u_grid * 2.0 - 2.0 + MAXHW;
  for (int row = 0; row < g; row++) {
    float cz = (float(row) + 0.5 - u_grid * 0.5) * 4.0;
    if (misses(slab(vec3(-side, 0.0, cz - MAXHW), vec3(side, 2.0 * MAXHH, cz + MAXHW), ro, ird), t3)) continue;
    for (int col = 0; col < g; col++) {
      int i = row * g + col;
      if (i >= n) break;
      float cx = (float(col) + 0.5 - u_grid * 0.5) * 4.0;
      if (misses(slab(vec3(cx - MAXHW, 0.0, cz - MAXHW), vec3(cx + MAXHW, 2.0 * MAXHH, cz + MAXHW), ro, ird), t3)) continue;
      float hw = W(i);
      vec2 hit = slab(vec3(cx - hw, 0.0, cz - hw), vec3(cx + hw, 2.0 * H(i), cz + hw), ro, ird);
      float tnear = hit.x;
      if (!(tnear <= hit.y && hit.y > 0.0 && tnear > 0.01)) continue;
      if (tnear < t0)       { t3 = t2w; i3 = i2; t2w = t1w; i2 = i1; t1w = t0; i1 = i0; t0 = tnear; i0 = i; }
      else if (tnear < t1w) { t3 = t2w; i3 = i2; t2w = t1w; i2 = i1; t1w = tnear; i1 = i; }
      else if (tnear < t2w) { t3 = t2w; i3 = i2; t2w = tnear; i2 = i; }
      else if (tnear < t3)  { t3 = tnear; i3 = i; }
    }
  }
  float tFloor = 1e9;
  if (rd.y < -1e-4) tFloor = -ro.y / rd.y;

  float hT[4] = float[4](t0, t1w, t2w, t3);
  int hI[4] = int[4](i0, i1, i2, i3);
  vec3 accum = vec3(0.0);
  float T = 1.0;
  for (int k = 0; k < 4; k++) {
    if (hI[k] < 0 || hT[k] >= tFloor || T < 0.05) break;
    vec3 p = ro + rd * hT[k];
    vec4 s = shadeTower(hI[k], p, tint);
    float a = s.a * exp(-hT[k] * 0.02);
    accum += T * s.rgb * a;
    T *= 1.0 - a;
  }

  float horizon = pow(max(0.0, 1.0 - abs(rd.y) * 4.0), 3.0);
  vec3 sky = tint * (0.012 + 0.18 * horizon);
  if (T > 0.04) {
    if (tFloor < 1e8) {
      vec3 fp = ro + rd * tFloor;
      float fog = exp(-tFloor * 0.03);
      float fine = clamp(fog * 1.3, 0.0, 1.0);
      accum += T * mix(sky, pcbFloor(fp.xz, tint2, fine), fog);
    } else {
      accum += T * sky;
    }
  }
  vec3 col = accum;
  col = mix(col, vec3(0.0, 0.0, 0.0), clamp(u_dive, 0.0, 1.0));
  return vec4(col, 1.0);
}`,
		1/lensLag, towerMaxHW, towerMaxHH, ftN, ftN, ftS, cameraGLSL())
}

func (g *gibson) camera() (ro, fwd, rgt, up vec3) {
	ro = vec3{g.cam.px, g.cam.py, g.cam.pz}
	cp := math.Cos(g.cam.pitch)
	fwd = norm(vec3{math.Sin(g.cam.yaw) * cp, math.Sin(g.cam.pitch), math.Cos(g.cam.yaw) * cp})
	rgt = norm(cross(fwd, vec3{0, 1, 0}))
	up = cross(rgt, fwd)
	return
}

func (g *gibson) rayAt(px, py float64) (vec3, vec3) {
	scx := (px/g.w*2 - 1) * (g.w / g.h)
	scy := -(py/g.h*2 - 1)
	ro, fwd, rgt, up := g.camera()
	rd := norm(add(add(scale(fwd, gibFocal), scale(rgt, scx)), scale(up, scy)))
	return ro, rd
}

func aabbHit(ro, rd, lo, hi vec3) (float64, bool) {
	tmin, tmax := 0.0, math.Inf(1)
	for i := 0; i < 3; i++ {
		if math.Abs(rd[i]) < 1e-9 {
			if ro[i] < lo[i] || ro[i] > hi[i] {
				return 0, false
			}
			continue
		}
		t1 := (lo[i] - ro[i]) / rd[i]
		t2 := (hi[i] - ro[i]) / rd[i]
		if t1 > t2 {
			t1, t2 = t2, t1
		}
		tmin = math.Max(tmin, t1)
		tmax = math.Min(tmax, t2)
		if tmin > tmax {
			return 0, false
		}
	}
	return tmin, true
}

func (g *gibson) pickTower(px, py float64) int {
	ro, rd := g.rayAt(g.barrelFwd(px, py))
	best, bestT := -1, math.Inf(1)
	for i, t := range g.towers {
		lo := vec3{t.cx - t.hw, 0, t.cz - t.hw}
		hi := vec3{t.cx + t.hw, 2 * t.hh, t.cz + t.hw}
		if tt, ok := aabbHit(ro, rd, lo, hi); ok && tt < bestT {
			best, bestT = i, tt
		}
	}
	return best
}

func (g *gibson) projectTop(t tower) (float64, float64, bool) {
	ro, fwd, rgt, up := g.camera()
	v := sub(vec3{t.cx, 2*t.hh + 0.4, t.cz}, ro)
	z := dot(v, fwd)
	if z < 0.1 {
		return 0, 0, false
	}
	sx := gibFocal * dot(v, rgt) / z
	sy := gibFocal * dot(v, up) / z
	px := (sx/(g.w/g.h) + 1) * g.w / 2
	py := (1 - sy) * g.h / 2
	if px < 0 || px > g.w || py < 0 || py > g.h {
		return 0, 0, false
	}
	return px, py, true
}

// onLeftDown records the press but does not select yet: a press that starts
// moving is a pan, and only a release without movement (onLeftUp) selects
func (g *gibson) onLeftDown(x, y float64) {
	g.steer(func() {
		g.panning = true
		g.dragMoved = false
		g.dragX, g.dragY = x, y
	})
}

func (g *gibson) onPan(x, y float64) {
	if !g.isOpen() || g.busy() || !g.panning {
		return
	}
	g.lastAct = time.Now()
	dx := x - g.dragX
	dy := y - g.dragY
	g.dragX, g.dragY = x, y
	if math.Hypot(dx, dy) > 1 {
		g.dragMoved = true
	}
	rx, rz, fx, fz := g.camGroundAxes()
	k := g.tgt.dist * 0.0016
	g.tgt.tx -= (rx*dx + fx*(-dy)) * k
	g.tgt.tz -= (rz*dx + fz*(-dy)) * k
}

func (g *gibson) onLeftUp(x, y float64) {
	g.take(func() {
		g.panning = false
		if !g.isOpen() || g.busy() || g.dragMoved {
			return
		}
		idx := g.pickTower(x, y)
		now := time.Now()
		if idx >= 0 && idx == g.lastPick && now.Sub(g.lastPickAt) < gibDblMs {
			g.lastPickAt = time.Time{}
			g.activateTower(idx)
			return
		}
		g.lastPick, g.lastPickAt = idx, now
		g.selectTower(idx)
	})
}

func (g *gibson) onZoom(x, y, dy float64) {
	g.steer(func() {
		g.tgt.dist = clampF(g.tgt.dist*math.Exp(dy*0.0016), gibMinDist, gibMaxDist)
	})
}

func (g *gibson) onRightDown(x, y float64) {
	g.steer(func() {
		g.orbiting = true
		g.dragX, g.dragY = x, y
	})
}

func (g *gibson) onOrbit(x, y float64) {
	if !g.isOpen() || g.busy() || !g.orbiting {
		return
	}
	g.lastAct = time.Now()
	dx := x - g.dragX
	dy := y - g.dragY
	g.dragX, g.dragY = x, y
	g.tgt.az -= dx * 0.006
	g.tgt.el = clampF(g.tgt.el+dy*0.005, gibMinEl, gibMaxEl)
}

func (g *gibson) selectTower(idx int) {
	g.sel = idx
	g.scene.SetUniform("u_sel", float64(idx))
	if idx < 0 {
		g.targetL.SetText("NO TARGET")
		g.hideNameplate()
		return
	}
	t := g.towers[idx]
	switch t.kind {
	case kindPortal:
		g.targetL.SetText("TARGET: [UPLINK] " + strings.ToUpper(filepath.Dir(g.dir)))
	case kindDir:
		g.targetL.SetText("TARGET: " + strings.ToUpper(t.name) + " · DIR")
	default:
		g.targetL.SetText(fmt.Sprintf("TARGET: %s · %s · %s",
			strings.ToUpper(t.name), typeCell(t.ent), human(t.ent.size)))
	}
	if t.kind != kindPortal {
		g.onTarget(t.name)
	}
	g.placeNameplate()
}

func (g *gibson) activateTower(idx int) {
	t := g.towers[idx]
	switch {
	case t.kind == kindPortal:
		g.diveTo(filepath.Dir(g.dir), t, true)
	case t.ent.opensDir():
		g.diveTo(filepath.Join(g.dir, t.name), t, false)
	default:
		g.view(g.dir, t.ent, false)
	}
}

func (g *gibson) diveTo(path string, t tower, up bool) {
	g.hideNameplate()
	target := orbit{
		tx: t.cx, ty: t.hh, tz: t.cz,
		dist: t.hw + 1.4, az: g.orb.az, el: 0.12,
	}
	if up {
		// the uplink rises up and out of the sector on the way to the parent
		target = orbit{tx: t.cx, ty: t.hh * 2, tz: t.cz, dist: g.orbitR() * 1.5, az: g.orb.az, el: gibMaxEl}
	}
	g.tweenOrbit(target, 0, 1, 650*time.Millisecond, func() {
		g.entryStyle = entryDive
		if up {
			g.entryStyle = entryUp
		}
		g.waiting = true
		g.open(path, func(err error) {
			// on success the app has already started the next city's load
			if err == nil || !g.isOpen() {
				return
			}
			g.waiting = false
			g.entryStyle = entryDefault
			g.tweenOrbit(g.vantage(g.orb.az), 1, 0, 500*time.Millisecond, nil)
		})
	})
}

func (g *gibson) placeNameplate() {
	if !g.isOpen() || g.idle || g.sel < 0 || g.sel >= len(g.towers) {
		return
	}
	t := g.towers[g.sel]
	px, py, ok := g.projectTop(t)
	if !ok {
		g.hideNameplate()
		return
	}
	px, py = g.barrelInv(px, py)
	label := "» " + t.name
	if t.kind == kindPortal {
		label = "» UPLINK"
	}
	g.nameLbl.SetText(label)
	g.nameLbl.Frame(clampF(px+8, 0, g.w-160), clampF(py-20+gibHudTop, gibHudTop, gibHudTop+g.h-16), 280, 16)
}

func (g *gibson) hideNameplate() {
	if g.nameLbl != nil {
		g.nameLbl.Frame(-500, -50, 280, 16)
	}
}

func (g *gibson) focusCmd() {
	if g.isOpen() && g.cmdField != nil {
		g.cmdField.Focus()
	}
}

func (g *gibson) runGibCmd(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if strings.HasPrefix(line, "/") {
		if !g.waiting {
			g.runFind(strings.TrimSpace(line[1:]))
		}
		return
	}
	fields := strings.Fields(line)
	verb := strings.ToLower(fields[0])
	arg := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
	switch verb {
	case "up", "..":
		g.goUp()
		return
	case "surface", "exit", "quit":
		g.exit()
		return
	case "cd", "home", "root", "help", "?", "crt", "hidden", "dotfiles", "pwd", "ls", "refresh", "rescan":
		if g.cmd != nil {
			g.cmd(line)
		}
		return
	}
	if g.waiting {
		return
	}
	switch verb {
	case "find", "f", "grep", "search":
		g.runFind(arg)
	case "next", "n":
		g.cycleMatch(1)
	case "prev", "p":
		g.cycleMatch(-1)
	case "clear", "unfind":
		g.clearFind()
		g.selectTower(-1)
	default:
		g.runFind(line)
	}
}

func (g *gibson) runFind(q string) {
	if !g.isOpen() || g.waiting {
		return
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		g.clearFind()
		return
	}
	if !g.mark(q) {
		g.scene.SetUniform("u_find", 0)
		g.findLbl.SetText("NO MATCH: " + strings.ToUpper(q))
		return
	}
	find := matchUniforms(g.matches)
	find["u_find"] = 1
	g.scene.SetUniforms(find)
	g.updateFindLbl()
	g.selectTower(g.matches[0])
	g.hideNameplate()
	g.frameTower(g.matches[0])
}

func (g *gibson) mark(q string) bool {
	g.matches = g.matches[:0]
	for i, t := range g.towers {
		if t.kind == kindPortal {
			continue
		}
		if strings.Contains(strings.ToLower(t.name), q) {
			g.matches = append(g.matches, i)
		}
	}
	g.findQuery = q
	g.matchIdx = 0
	g.searchOn = len(g.matches) > 0
	return g.searchOn
}

func (g *gibson) cycleMatch(delta int) {
	if !g.searchOn || len(g.matches) == 0 {
		g.findLbl.SetText("NO ACTIVE SEARCH")
		return
	}
	g.matchIdx = (g.matchIdx + delta + len(g.matches)) % len(g.matches)
	g.updateFindLbl()
	idx := g.matches[g.matchIdx]
	g.selectTower(idx)
	g.hideNameplate()
	g.frameTower(idx)
}

func (g *gibson) clearFind() {
	g.searchOn, g.findQuery, g.matches, g.matchIdx = false, "", nil, 0
	if g.scene != nil {
		g.scene.SetUniform("u_find", 0)
	}
	if g.findLbl != nil {
		g.findLbl.SetText("")
	}
}

func (g *gibson) updateFindLbl() {
	g.findLbl.SetText(fmt.Sprintf("MATCH %d/%d: %s",
		g.matchIdx+1, len(g.matches), strings.ToUpper(g.findQuery)))
}

func (g *gibson) frameTower(idx int) {
	g.take(func() {
		if idx < 0 || idx >= len(g.towers) {
			return
		}
		t := g.towers[idx]
		to := orbit{
			tx: t.cx, ty: t.hh, tz: t.cz,
			dist: clampF(t.hw*3.0+9.0, gibMinDist, gibMaxDist),
			az:   g.orb.az, el: 0.5,
		}
		g.tweenOrbit(to, 0, 0, 700*time.Millisecond, func() {
			if g.sel >= 0 {
				g.placeNameplate()
			}
		})
	})
}

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
