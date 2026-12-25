package main

import (
	"maps"
	"os"
	"strings"
	"time"

	"cfe/sound"

	caution "github.com/nullentropy/caution"
)

const (
	titlebarH  = 66.0
	contentPad = 12.0
	dockGap    = 10.0
	footerH    = 18.0
	cmdBarH    = 30.0
	cardHeadH  = 34.0
	cardInset  = 6.0
	sidebarW   = 232.0
	feedH      = 168.0

	typeCaption = 11.0
	typeBody    = 12.0
	typeUI      = 13.0
	typeTitle   = 15.0

	slowRead = 150 * time.Millisecond
)

const (
	tierSmall = iota
	tierNormal
	tierWide
)

func tierFor(w float64) int {
	switch {
	case w < 860:
		return tierSmall
	case w < 1180:
		return tierNormal
	}
	return tierWide
}

var lightsW float64

func lightsInset(fullscreen bool) float64 {
	if !customChrome || fullscreen {
		return 0
	}
	return lightsW
}

func fullA(inset float64) caution.A {
	return caution.A{
		Left: caution.Px(inset), Top: caution.Px(inset),
		Right: caution.Px(inset), Bottom: caution.Px(inset),
	}
}

func sans(text string, size float64, color string) *caution.LabelNode {
	return caution.Label(text).FontSize(size).Color(color)
}

func mono(text string, size float64, color string) *caution.LabelNode {
	return caution.Label(text).Mono().FontSize(size).Color(color)
}

func onoff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

type reads struct {
	gen     int
	pending bool
}

func (r *reads) start() int {
	r.gen++
	r.pending = true
	return r.gen
}

func (r *reads) cancel() {
	r.gen++
	r.pending = false
}

func (r *reads) land(gen int) bool {
	if gen != r.gen {
		return false
	}
	r.pending = false
	return true
}

func (r *reads) waitingOn(gen int) bool { return gen == r.gen && r.pending }

type corner struct {
	n     *caution.PanelNode
	inner bool
}

func (c corner) radius(t theme) float64 {
	if c.inner {
		return max(0, panelRadius(t)-2)
	}
	return panelRadius(t)
}

type app struct {
	s    *caution.Session
	post func(func())
	list func(path string) ([]entry, error)

	x       *explorer
	folders folderTree
	pf      prefs
	th      theme
	saveCh  chan prefs
	gib     *gibson

	root *caution.PanelNode
	pane *caution.DockNode

	headRow, statusRow          *caution.StackNode
	clockSlot, bodyHost         *caution.PanelNode
	wordmark, clockLbl, dateLbl *caution.LabelNode
	pathLbl, statusLbl          *caution.LabelNode
	countsLbl, accessLbl        *caution.LabelNode
	pvName, pvMeta              *caution.LabelNode
	pvScroll                    *caution.ScrollNode
	table                       *caution.TableNode
	tree                        *caution.TreeNode
	feed                        *caution.ShaderNode
	cmdField                    *caution.TextFieldNode
	body                        caution.Node
	sidebar                     *caution.DockNode
	filesCard, previewCd        *caution.PanelNode
	tier                        int
	corners                     []corner

	fullscreen bool
	nav        reads
	seeking    bool
	seekIdx    int
	previews   reads
	views      reads

	accessGen, hackGen int
	virusRunning       bool
}

func mount(s *caution.Session) caution.Node {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "/"
	}
	a := newApp(home, loadPrefs())
	a.s, a.post, a.fullscreen = s, s.Update, s.Fullscreen()
	go a.savePrefs()

	useFonts(s)
	s.SetTheme(a.th.Tokens)
	s.SetMetrics(metricsFor(a.th))
	s.SetTitle("cfe")

	a.gib = newGibson(gibsonDeps{
		s:          s,
		root:       a.root,
		app:        a.pane,
		open:       func(path string, done func(error)) { a.open(path, newVisit, done) },
		view:       a.view,
		cur:        func() string { return a.x.cur },
		ents:       func() []entry { return a.x.rows },
		theme:      func() string { return a.th.Name },
		onTarget:   a.target,
		crt:        a.crt,
		cmd:        a.runCmd,
		fullscreen: func() bool { return a.fullscreen },
		soundOn:    func() bool { return a.pf.Sound },
	})

	vw, _ := s.Viewport()
	if vw < 100 {
		vw = float64(a.pf.WinW)
	}
	a.layout(tierFor(vw), vw)
	a.applyChrome()
	a.applyCRT()
	a.applySound()
	a.rebuildMenu()

	s.OnFullscreen(func(on bool) {
		a.fullscreen = on
		a.applyChrome()
	})
	s.OnVisible(a.gib.setVisible)
	s.OnResize(func(w, h float64) {
		a.layout(tierFor(w), w)
		a.gib.relayout()
		if w >= 640 && h >= 480 {
			a.pf.WinW, a.pf.WinH = int(w), int(h)
			a.persist()
		}
	})
	s.OnShortcut("cmd+l", func() {
		if a.gib.isOpen() {
			a.gib.focusCmd()
		} else {
			a.cmdField.Focus()
		}
	})
	s.OnAux(func(button int) {
		switch button {
		case 4:
			a.back()
		case 5:
			a.forward()
		}
	})
	go a.tickClock()

	first := startDir
	if first == "" {
		first = home
	}
	a.openFirst(first, home, "/")
	return a.root
}

func newApp(home string, pf prefs) *app {
	if pf.ColW == nil {
		pf.ColW = map[string]float64{}
	}
	th, _ := themeByName(pf.Identity)
	a := &app{
		post:   func(fn func()) { fn() },
		list:   readDir,
		x:      newExplorer(home, pf.Hidden),
		pf:     pf,
		th:     th,
		saveCh: make(chan prefs, 8),
		tier:   -1,
	}
	a.gib = newGibson(gibsonDeps{})
	a.build()
	return a
}

func (a *app) build() {
	a.table = a.fileTable()
	a.tree = a.folderTreeView()
	feed := accentRGB(a.th.Name)
	feed[caution.UFPS] = feedFPS
	a.feed = caution.Shader(caution.FX{Frag: gibsonFrag, Animate: true, Uniforms: feed}).Anchor(fullA(0))

	a.pvName = sans("No selection", typeTitle, "$ink").Weight(650).Selectable()
	a.pvMeta = mono("", typeCaption, "$inkDim").Wrap()
	a.pvScroll = caution.Scroll()

	feedCard := a.card("Gibson", caution.Panel().Kids(
		a.feed,
		caution.Glass().HoverFill("#ffffff10").Tip("Fly this folder in 3D (⌘G)").Anchor(fullA(0)).
			OnPick(func(_, _ float64, _ caution.Node) { a.gib.enter() })),
		mono("live", typeCaption, "$inkFaint"))
	a.sidebar = caution.Dock().Gap(dockGap).Kids(
		feedCard.Dock("bottom").Height(feedH),
		a.card("Folders", a.tree))
	a.filesCard = a.card("Files", a.table)
	a.previewCd = a.card("Preview", caution.Dock().Kids(
		caution.VStack().Pad(12).Gap(6).Dock("top").Kids(a.pvName, a.pvMeta),
		caution.Panel().Bg("$edgeSoft").Height(1).Dock("top"),
		a.pvScroll))

	header := a.header()
	footer, cmdBar := a.footer(), a.commandBar()
	a.bodyHost = caution.Panel()
	a.pane = caution.Dock().Anchor(fullA(0)).Kids(
		header,
		caution.Dock().Pad(contentPad).Gap(dockGap).Kids(footer, cmdBar, a.bodyHost))
	a.root = caution.Panel().Bg("$bg").Kids(a.pane)
}

func (a *app) round(n *caution.PanelNode, inner bool) *caution.PanelNode {
	c := corner{n, inner}
	a.corners = append(a.corners, c)
	return n.Radius(c.radius(a.th))
}

func (a *app) card(title string, body caution.Node, head ...caution.Node) *caution.PanelNode {
	c := a.round(caution.Panel().Bg("$panel").Border("$edgeSoft", 1).Clips(), false).Kids(
		sans(strings.ToUpper(title), typeCaption, "$inkDim").Weight(650).
			Anchor(caution.A{Left: caution.Px(14), Top: caution.Px(11)}),
		a.round(caution.Panel().Bg("$panelInset").Clips(), true).Kids(body.Base().Anchor(fullA(0))).
			Anchor(caution.A{Left: caution.Px(cardInset), Right: caution.Px(cardInset),
				Top: caution.Px(cardHeadH), Bottom: caution.Px(cardInset)}),
	)
	if len(head) > 0 {
		c.Add(caution.HStack().Gap(8).Align("center").
			Anchor(caution.A{Right: caution.Px(12), Top: caution.Px(6)}).Height(22).Kids(head...))
	}
	return c
}

func (a *app) header() *caution.PanelNode {
	a.wordmark = sans("cfe", typeTitle, "$ink").Weight(650)
	a.clockLbl = mono(time.Now().Format("15:04"), typeBody, "$inkDim")
	a.dateLbl = sans(time.Now().Format("Mon 2 Jan"), typeCaption, "$inkFaint")
	a.clockSlot = caution.Panel().Width(72).Height(32).Clips().Kids(
		caution.VStack().Gap(1).Align("end").Anchor(caution.A{Right: caution.Px(0), CenterY: caution.Px(0)}).
			Kids(a.clockLbl, a.dateLbl))
	a.pathLbl = mono("/", typeBody, "$ink").Selectable()

	arrow := func(glyph, tip string, fn func()) *caution.ButtonNode {
		return caution.Button(glyph).Tip(tip).OnClick(fn).Width(30)
	}
	pathBox := a.round(caution.Panel().Bg("$panelInset").Border("$edgeSoft", 1).Height(30).Grow(1).Clips(), true).Kids(
		a.pathLbl.Anchor(caution.A{Left: caution.Px(10), Right: caution.Px(10), CenterY: caution.Px(0)}))
	a.headRow = caution.HStack().Gap(10).Align("center").Kids(
		caution.HStack().Gap(8).Align("center").Kids(
			a.round(caution.Panel().Bg("$accent").Width(10).Height(10), true),
			a.wordmark),
		caution.Panel().Width(6),
		caution.HStack().Gap(4).Align("center").Kids(
			arrow("‹", "Back (⌘[)", a.back),
			arrow("›", "Forward (⌘])", a.forward),
			arrow("↑", "Up one level (⌘U)", a.up)),
		pathBox,
		caution.HStack().Gap(6).Align("center").Kids(
			caution.Button("Home").Tip("Your home folder (⇧⌘G)").OnClick(a.goHome),
			caution.Button("Refresh").Tip("Re-read this folder (⌘R)").OnClick(a.refresh),
			caution.Button("Gibson").Primary().Tip("Fly this folder in 3D (⌘G)").OnClick(func() { a.gib.toggle() })),
		a.clockSlot,
	)
	return caution.Panel().Bg("$titlebar").Clips().WindowDrag().Dock("top").Height(titlebarH).Kids(
		caution.Panel().Bg("$edgeSoft").Height(1).
			Anchor(caution.A{Left: caution.Px(0), Right: caution.Px(0), Bottom: caution.Px(0)}),
		a.headRow)
}

func (a *app) footer() *caution.PanelNode {
	a.statusLbl = mono("", 10.5, "$inkDim")
	a.countsLbl = mono("", 10.5, "$inkFaint")
	a.accessLbl = mono("", 10.5, "$inkFaint").Weight(650)
	a.statusRow = caution.HStack().Gap(14).Align("center").Anchor(caution.A{
		Left: caution.Px(4), Right: caution.Px(4), Top: caution.Px(0), Bottom: caution.Px(0)}).Kids(
		a.statusLbl, caution.Panel().Grow(1), a.accessLbl, a.countsLbl)
	return caution.Panel().Height(footerH).Dock("bottom").Kids(a.statusRow)
}

func (a *app) commandBar() *caution.PanelNode {
	a.cmdField = caution.TextField("").Mono().FontSize(typeBody).
		Placeholder("Type a command: cd ~, find <text>, gibson, or help").Grow(1)
	a.cmdField.OnCommit(func(v string) {
		if v = strings.TrimSpace(v); v != "" {
			a.cmdField.ClearValue()
			a.runCmd(v)
		}
	})
	return caution.Panel().Height(cmdBarH).Dock("bottom").Kids(
		caution.HStack().Gap(10).Align("center").Anchor(caution.A{
			Left: caution.Px(4), Right: caution.Px(4), Top: caution.Px(0), Bottom: caution.Px(0)}).Kids(
			mono("›", typeTitle, "$accent").Weight(700),
			a.cmdField,
			mono("⌘L", typeCaption, "$inkFaint")))
}

func (a *app) layout(t int, vw float64) {
	if t == a.tier {
		return
	}
	a.tier = t
	var next caution.Node
	switch t {
	case tierSmall:
		p := caution.Panel().Anchor(fullA(0))
		a.bodyHost.Add(p)
		p.Add(a.filesCard.Anchor(fullA(0)))
		next = p
	case tierNormal:
		sp := caution.HSplit().Pos(sidebarW).Min(190, 380).Anchor(fullA(0))
		a.bodyHost.Add(sp)
		sp.Add(a.sidebar)
		sp.Add(a.filesCard)
		next = sp
	default:
		avail := vw - 2*contentPad - sidebarW - 12
		mid := caution.HSplit().Pos(max(380, avail*0.62)).Min(380, 240)
		sp := caution.HSplit().Pos(sidebarW).Min(190, 640).Anchor(fullA(0))
		a.bodyHost.Add(sp)
		sp.Add(a.sidebar)
		sp.Add(mid)
		mid.Add(a.filesCard)
		mid.Add(a.previewCd)
		next = sp
	}
	if a.body != nil {
		a.body.Remove()
	}
	a.body = next
	clockW := 72.0
	if t == tierSmall {
		clockW = 0
	}
	a.clockSlot.Width(clockW)
}

func (a *app) applyChrome() {
	a.headRow.Anchor(caution.A{
		Left: caution.Px(14 + lightsInset(a.fullscreen)), Right: caution.Px(14), CenterY: caution.Px(0)})
	a.gib.applyChrome()
}

func (a *app) applyTheme(name string) {
	t, ok := themeByName(name)
	if !ok {
		return
	}
	a.th, a.pf.Identity = t, t.Name
	a.s.SetTheme(t.Tokens)
	a.s.SetMetrics(metricsFor(t))
	for _, c := range a.corners {
		c.n.Radius(c.radius(t))
	}
	a.feed.SetUniforms(accentRGB(t.Name))
	a.gib.setTint(t.Name)
	a.setStatus("Theme: " + t.Name)
	a.persist()
}

func (a *app) crt() crtMode { return crtMode{on: a.pf.CRT, flicker: a.pf.Flicker} }

func (a *app) applyCRT() {
	a.crt().apply(a.pane)
	a.gib.applyCrt(a.crt())
}

func (a *app) applySound() {
	if !a.pf.Sound {
		a.s.SetSounds(map[string]string{})
		a.s.StopAll()
		return
	}
	a.s.PreloadSounds(sound.Preload()...)
	a.s.SetSounds(sound.Gestures())
	if a.gib.isOpen() {
		a.s.Loop(sound.Ambient())
	}
}

func (a *app) persist() {
	p := a.pf
	p.Hidden = a.x.showHidden
	p.ColW = maps.Clone(a.pf.ColW)
	select {
	case a.saveCh <- p:
	default:
	}
}

func (a *app) savePrefs() {
	for {
		select {
		case <-a.s.Done():
			return
		case p := <-a.saveCh:
		drain:
			for {
				select {
				case p = <-a.saveCh:
				default:
					break drain
				}
			}
			savePrefs(p)
		}
	}
}

func (a *app) tickClock() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.s.Done():
			return
		case <-t.C:
			a.post(func() {
				now := time.Now()
				a.clockLbl.SetText(now.Format("15:04"))
				a.dateLbl.SetText(now.Format("Mon 2 Jan"))
			})
		}
	}
}

func (a *app) later(d time.Duration, fn func()) {
	time.AfterFunc(d, func() { a.post(fn) })
}

func (a *app) setStatus(msg string) { a.statusLbl.SetText(msg) }

func (a *app) flashAccess(ok bool, msg string) {
	a.accessGen++
	gen := a.accessGen
	if ok {
		a.accessLbl.SetText("Access granted").Color("$accent")
	} else {
		a.accessLbl.SetText("Access denied").Color("$crit")
		if msg != "" {
			a.setStatus(msg)
		}
	}
	a.later(2400*time.Millisecond, func() {
		if gen == a.accessGen {
			a.accessLbl.SetText("")
		}
	})
}
