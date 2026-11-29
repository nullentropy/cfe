package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cfe/sound"

	caution "github.com/nullentropy/caution"
)

const helpText = `COMMANDS
  cd <path>          open a folder (~, .., relative or absolute)
  <path>             typing a folder's path opens it too
  up, home, root     parent folder, home folder, filesystem root
  find <text>        filter the current folder
  clear              drop the filter
  hidden             show or hide dotfiles
  refresh, ls        re-read the current folder
  pwd                show the current path
  crt                toggle the CRT effect
  gibson             fly the folder in 3D (⌘G)
  help, ?            this list

THEMES
  graphite, deep, lamp, harbour, ash, atrium, dune, beacon
  kernel, daemon, warden, oracle, ghost

THE GIBSON
  Drag pans, scroll zooms, right-drag orbits. Click a tower to
  target it, double-click to jack in; the obelisk goes up a level.
  ⌘L opens its prompt: type a name to search, next and prev to
  cycle. Left alone, the camera drifts, and sometimes runs the
  streets between the towers.

MOUSE
  Open, View         open a folder or read a file
  Side buttons       back and forward through history
  Right-click        more actions on the file list
  Column headers     sort; drag the dividers to resize
  Folder tree        dotfiles never appear in the tree`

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

func sans(text string, size float64, color string) *caution.Node {
	return caution.Label(text).FontSize(size).Color(color)
}

func mono(text string, size float64, color string) *caution.Node {
	return caution.Label(text).Mono().FontSize(size).Color(color)
}

func onoff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func mount(s *caution.Session) *caution.Node {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "/"
	}

	pf := loadPrefs()
	cur := "/"
	var history []string // visited sectors, for the mouse back/forward buttons
	histIdx := -1
	navigatingHist := false
	var entries []entry
	var rows []entry
	showHidden := pf.Hidden
	filter := ""
	sortKey, sortAsc := "name", true
	themeName := pf.Identity
	crtOn, flickerOn := pf.CRT, pf.Flicker
	soundOn := pf.Sound
	soundReady := false
	var applySound func()
	winW, winH := pf.WinW, pf.WinH
	colW := pf.ColW
	if colW == nil {
		colW = map[string]float64{}
	}
	selKey := ""
	accessGen, hackGen := 0, 0
	virusRunning := false

	var nav func(path string) bool
	var appPane, root, statusRow *caution.Node
	var gib *gibson

	saveCh := make(chan prefs, 8)
	go func() {
		for {
			select {
			case <-s.Done():
				return
			case p := <-saveCh:
			drain:
				for {
					select {
					case p = <-saveCh:
					default:
						break drain
					}
				}
				savePrefs(p)
			}
		}
	}()

	persist := func() {
		cw := make(map[string]float64, len(colW))
		for k, v := range colW {
			cw[k] = v
		}
		select {
		case saveCh <- prefs{Identity: themeName, CRT: crtOn, Flicker: flickerOn,
			Sound: soundOn, Hidden: showHidden, WinW: winW, WinH: winH, ColW: cw}:
		default:
		}
	}

	th, _ := themeByName(themeName)
	useFonts(s)
	s.SetTheme(th.Tokens)
	s.SetMetrics(metricsFor(th))
	s.SetTitle("cfe")

	type rounded struct {
		n     *caution.Node
		inner bool
	}
	var roundeds []rounded
	round := func(n *caution.Node, inner bool) *caution.Node {
		roundeds = append(roundeds, rounded{n, inner})
		r := panelRadius(th)
		if inner {
			r = max(0, r-2)
		}
		return n.Radius(r)
	}

	card := func(title string, body *caution.Node, head ...*caution.Node) *caution.Node {
		c := round(caution.Panel().Bg("$panel").Border("$edgeSoft", 1).Clips(), false).Kids(
			sans(strings.ToUpper(title), typeCaption, "$inkDim").Weight(650).
				Anchor(caution.A{Left: caution.Px(14), Top: caution.Px(11)}),
			round(caution.Panel().Bg("$panelInset").Clips(), true).Kids(body.Anchor(fullA(0))).
				Anchor(caution.A{Left: caution.Px(cardInset), Right: caution.Px(cardInset),
					Top: caution.Px(cardHeadH), Bottom: caution.Px(cardInset)}),
		)
		if len(head) > 0 {
			c.Add(caution.HStack().Gap(8).Align("center").
				Anchor(caution.A{Right: caution.Px(12), Top: caution.Px(6)}).H(22).Kids(head...))
		}
		return c
	}

	wordmark := sans("cfe", typeTitle, "$ink").Weight(650)
	fullscreen := s.Fullscreen()
	headRow := caution.HStack().Gap(10).Align("center")
	applyChrome := func() {
		headRow.Anchor(caution.A{
			Left: caution.Px(14 + lightsInset(fullscreen)), Right: caution.Px(14), CenterY: caution.Px(0)})
		if gib != nil {
			gib.applyChrome()
		}
	}
	applyChrome()
	s.OnFullscreen(func(on bool) {
		fullscreen = on
		applyChrome()
	})
	clockLbl := mono(time.Now().Format("15:04"), typeBody, "$inkDim")
	dateLbl := sans(time.Now().Format("Mon 2 Jan"), typeCaption, "$inkFaint")
	clockSlot := caution.Panel().W(72).H(32).Clips().Kids(
		caution.VStack().Gap(1).Align("end").Anchor(caution.A{Right: caution.Px(0), CenterY: caution.Px(0)}).
			Kids(clockLbl, dateLbl))

	pathLbl := mono("/", typeBody, "$ink").Selectable()
	back := func() {
		if histIdx > 0 {
			navigatingHist = true
			if nav(history[histIdx-1]) {
				histIdx--
			}
			navigatingHist = false
		}
	}
	forward := func() {
		if histIdx < len(history)-1 {
			navigatingHist = true
			if nav(history[histIdx+1]) {
				histIdx++
			}
			navigatingHist = false
		}
	}
	navBtn := func(glyph, tip string, fn func()) *caution.Node {
		return caution.Button(glyph).Tip(tip).OnClick(fn).W(30)
	}
	backBtn := navBtn("‹", "Back (⌘[)", back)
	fwdBtn := navBtn("›", "Forward (⌘])", forward)
	upBtn := navBtn("↑", "Up one level (⌘U)", func() { nav(filepath.Dir(cur)) })
	homeBtn := caution.Button("Home").Tip("Your home folder (⇧⌘G)").OnClick(func() { nav(home) })
	scanBtn := caution.Button("Refresh").Tip("Re-read this folder (⌘R)").OnClick(func() { nav(cur) })
	gibBtn := caution.Button("Gibson").Primary().Tip("Fly this folder in 3D (⌘G)").OnClick(func() {
		if gib != nil {
			gib.toggle()
		}
	})

	statusLbl := mono("", 10.5, "$inkDim")
	countsLbl := mono("", 10.5, "$inkFaint")
	accessLbl := mono("", 10.5, "$inkFaint").Weight(650)

	pvName := sans("No selection", typeTitle, "$ink").Weight(650).Selectable()
	pvMeta := mono("", typeCaption, "$inkDim").Wrap()
	pvScroll := caution.Scroll()
	setPvBody := func(text string, color string) {
		pvScroll.Clear()
		pvScroll.Add(mono(text, 11.5, color).Wrap().Selectable().
			Anchor(caution.A{Left: caution.Px(12), Top: caution.Px(10), Right: caution.Px(12)}))
	}

	cols := []caution.Col{
		{Key: "mark", Title: "", Width: 24},
		{Key: "name", Title: "Name", Weight: 3},
		{Key: "type", Title: "Kind", Width: 64},
		{Key: "size", Title: "Size", Width: 80},
		{Key: "mode", Title: "Permissions", Width: 100},
		{Key: "mod", Title: "Modified", Width: 128},
		{Key: "open", Title: "", Width: 64, Kind: "button"},
	}

	for i := range cols {
		if w, ok := colW[cols[i].Key]; ok {
			cols[i].Width, cols[i].Weight = w, 0
		}
	}
	table := caution.Table(cols, 0).RowKey(1)

	tree := caution.Tree([]caution.Col{{Key: "node", Title: "Name"}}, nil)

	gibsonFeed := caution.Shader(caution.FX{Frag: gibsonFrag, Animate: true, Uniforms: accentRGB(themeName)}).
		Anchor(fullA(0))

	cmdField := caution.TextField("").Mono().FontSize(typeBody).
		Placeholder("Type a command: cd ~, find <text>, gibson, or help").Fill(1)

	setStatus := func(msg string) { statusLbl.SetText(msg) }

	flashAccess := func(ok bool, msg string) {
		accessGen++
		gen := accessGen
		if ok {
			accessLbl.SetText("Access granted").SetColor("$accent")
		} else {
			accessLbl.SetText("Access denied").SetColor("$crit")
			if msg != "" {
				setStatus(msg)
			}
		}
		time.AfterFunc(2400*time.Millisecond, func() {
			s.Update(func() {
				if gen == accessGen {
					accessLbl.SetText("")
				}
			})
		})
	}

	resolve := func(p string) string {
		p = strings.TrimSpace(p)
		switch {
		case p == "~":
			return home
		case strings.HasPrefix(p, "~/"):
			return filepath.Join(home, p[2:])
		case filepath.IsAbs(p):
			return filepath.Clean(p)
		}
		return filepath.Join(cur, p)
	}

	entryByName := func(name string) (entry, bool) {
		for _, e := range rows {
			if e.name == name {
				return e, true
			}
		}
		return entry{}, false
	}

	plural := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}

	rebuild := func() {
		list := make([]entry, 0, len(entries))
		for _, e := range entries {
			if !showHidden && strings.HasPrefix(e.name, ".") {
				continue
			}
			if filter != "" && !strings.Contains(strings.ToLower(e.name), filter) {
				continue
			}
			list = append(list, e)
		}
		sortEntries(list, sortKey, sortAsc)
		rows = rows[:0]
		if cur != "/" {
			rows = append(rows, entry{name: "..", dir: true})
		}
		rows = append(rows, list...)
		table.SetRowCount(len(rows))
		nd, nf, sz := 0, 0, int64(0)
		for _, e := range list {
			if e.dir {
				nd++
			} else {
				nf++
				sz += e.size
			}
		}
		c := fmt.Sprintf("%s · %s · %s", plural(nd, "folder", "folders"), plural(nf, "file", "files"), human(sz))
		if filter != "" {
			c = fmt.Sprintf("matching \"%s\" · %s", filter, c)
		}
		countsLbl.SetText(c)
	}

	showPreviewFor := func(key string) {
		if key == "" || key == ".." {
			pvName.SetText("No selection")
			pvMeta.SetText("")
			setPvBody("Select a file to preview it.", "$inkFaint")
			return
		}
		e, ok := entryByName(key)
		if !ok {
			return
		}
		full := filepath.Join(cur, e.name)
		pvName.SetText(e.name)
		mod := "unknown"
		if !e.mod.IsZero() {
			mod = e.mod.Format("2006-01-02 15:04")
		}
		if e.dir {
			pvMeta.SetText(fmt.Sprintf("%s · %s\n%s", kindCell(e), mod, e.mode.String()))
			des, err := os.ReadDir(full)
			if err != nil {
				setPvBody("Can't read this folder.\n"+err.Error(), "$crit")
				return
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%s\n\n", plural(len(des), "item", "items"))
			for i, de := range des {
				if i >= 40 {
					fmt.Fprintf(&b, "… and %d more\n", len(des)-i)
					break
				}
				name := de.Name()
				if de.IsDir() {
					name += "/"
				}
				fmt.Fprintf(&b, "%s\n", name)
			}
			setPvBody(b.String(), "$ink")
			return
		}
		pvMeta.SetText(fmt.Sprintf("%s · %s · %s\n%s", kindCell(e), human(e.size), mod, e.mode.String()))
		data, trunc, err := readCap(full, 4096)
		if err != nil {
			setPvBody("Can't read this file.\n"+err.Error(), "$crit")
			return
		}
		if isText(data) {
			txt := clipLines(string(data), 48, 160)
			if trunc {
				txt += "\n\n… open it to read the rest"
			}
			setPvBody(txt, "$ink")
		} else {
			n := min(1024, len(data))
			setPvBody("Binary file. The first "+human(int64(n))+" as hex:\n\n"+hexDump(data[:n], 8), "$inkDim")
		}
	}

	openViewer := func(e entry, forceHex bool) {
		full := filepath.Join(cur, e.name)
		data, trunc, err := readCap(full, 64<<10)
		if err != nil {
			flashAccess(false, err.Error())
			return
		}
		var body string
		limit := "64 KB"
		if !forceHex && isText(data) {
			body = clipLines(string(data), 2000, 400)
		} else {
			if len(data) > 8<<10 {
				data, trunc = data[:8<<10], true
			}
			limit = "8 KB"
			body = hexDump(data, 16)
		}
		if trunc {
			body += "\n… truncated at " + limit
		}
		meta := fmt.Sprintf("%s · %s · %s", full, human(e.size), e.mode.String())
		dlg := caution.Dialog(e.name).CardSize(880, 580)
		dlg.OnDismiss(func() { dlg.Remove() })
		dlg.Kids(caution.DockPanel().Anchor(fullA(0)).Kids(
			caution.VStack().Pad(12).Dock("top").Kids(
				mono(meta, typeCaption, "$inkDim").Selectable()),
			caution.Scroll().Kids(
				mono(body, typeBody, "$ink").Wrap().Selectable().
					Anchor(caution.A{Left: caution.Px(14), Top: caution.Px(4), Right: caution.Px(14)})),
		))
		root.Add(dlg)
	}

	activate := func(key string, forceHex bool) {
		if key == "" {
			return
		}
		if key == ".." {
			nav(filepath.Dir(cur))
			return
		}
		e, ok := entryByName(key)
		if !ok {
			return
		}
		full := filepath.Join(cur, e.name)
		if e.dir {
			nav(full)
			return
		}
		if fi, err := os.Stat(full); err == nil && fi.IsDir() {
			nav(full)
			return
		}
		openViewer(e, forceHex)
	}

	type dnode struct {
		name   string
		loaded bool
		kids   []*dnode
	}
	rootD := &dnode{name: "/"}
	lookupD := func(path string) *dnode {
		if path == "/" {
			return rootD
		}
		d := rootD
		for _, seg := range strings.Split(strings.Trim(path, "/"), "/") {
			var next *dnode
			for _, k := range d.kids {
				if k.name == seg {
					next = k
					break
				}
			}
			if next == nil {
				return nil
			}
			d = next
		}
		return d
	}
	loadD := func(dn *dnode, path string) error {
		des, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		dn.kids = dn.kids[:0]
		for _, de := range des {
			if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
				continue
			}
			dn.kids = append(dn.kids, &dnode{name: de.Name()})
		}
		sort.Slice(dn.kids, func(i, j int) bool {
			return strings.ToLower(dn.kids[i].name) < strings.ToLower(dn.kids[j].name)
		})
		dn.loaded = true
		return nil
	}
	var buildItems func(dn *dnode, path string) []caution.TreeItem
	buildItems = func(dn *dnode, path string) []caution.TreeItem {
		items := make([]caution.TreeItem, 0, len(dn.kids))
		for _, k := range dn.kids {
			p := filepath.Join(path, k.name)
			it := caution.TreeItem{Key: p, Cells: []string{k.name}}
			if k.loaded {
				it.Kids = buildItems(k, p)
			} else {
				it.Kids = []caution.TreeItem{{Key: p + "\x00", Cells: []string{"…"}}}
			}
			items = append(items, it)
		}
		return items
	}
	refreshTree := func() {
		tree.SetTreeItems([]caution.TreeItem{{Key: "/", Cells: []string{"/"}, Kids: buildItems(rootD, "/")}})
	}
	expandTo := func(path string) {
		if loadD(rootD, "/") != nil {
			return
		}
		keys := []string{"/"}
		d, p := rootD, "/"
		for _, seg := range strings.Split(strings.Trim(path, "/"), "/") {
			if seg == "" {
				break
			}
			var next *dnode
			for _, k := range d.kids {
				if k.name == seg {
					next = k
					break
				}
			}
			if next == nil {
				break
			}
			p = filepath.Join(p, seg)
			if !next.loaded && loadD(next, p) != nil {
				break
			}
			keys = append(keys, p)
			d = next
		}
		refreshTree()
		tree.Expand(keys...)
	}

	nav = func(path string) bool {
		path = filepath.Clean(path)
		ents, err := readDir(path)
		if err != nil {
			flashAccess(false, err.Error())
			return false
		}
		cur = path
		if !navigatingHist && (histIdx < 0 || history[histIdx] != path) {
			history = append(history[:histIdx+1], path) // a new nav drops any forward entries
			histIdx = len(history) - 1
		}
		entries = ents
		filter = ""
		selKey = ""
		rebuild()
		pathLbl.SetText(path)
		table.SetSelectedKey("")
		showPreviewFor("")
		tree.SetSelectedKey(path)
		setStatus(plural(len(ents), "item", "items") + " in " + filepath.Base(path))
		if gib != nil && gib.isOpen() {
			gib.refresh()
		}
		return true
	}

	applyTheme := func(name string) {
		t, ok := themeByName(name)
		if !ok {
			return
		}
		th = t
		themeName = t.Name
		s.SetTheme(t.Tokens)
		s.SetMetrics(metricsFor(t))
		for _, r := range roundeds {
			rad := panelRadius(t)
			if r.inner {
				rad = max(0, rad-2)
			}
			r.n.Radius(rad)
		}
		gibsonFeed.SetUniforms(accentRGB(t.Name))
		if gib != nil {
			gib.setTint(t.Name)
		}
		setStatus("Theme: " + t.Name)
		persist()
	}
	crtState := func() (frag string, animate bool, curve float64) {
		switch {
		case !crtOn:
			return crtPass, false, 0
		case flickerOn:
			return crtFlicker, true, crtCurve
		default:
			return crtStatic, false, crtCurve
		}
	}
	applyCRT := func() {
		frag, animate, _ := crtState()
		appPane.SetProp("effect", map[string]any{"frag": frag, "animate": animate})
		if gib != nil {
			gib.applyCrt(crtState())
		}
	}

	showHelp := func() {
		dlg := caution.Dialog("Commands").CardSize(620, 560)
		dlg.OnDismiss(func() { dlg.Remove() })
		dlg.Kids(caution.Scroll().Anchor(fullA(0)).Kids(
			mono(helpText, typeBody, "$ink").Wrap().Selectable().
				Anchor(caution.A{Left: caution.Px(18), Top: caution.Px(14), Right: caution.Px(18)})))
		root.Add(dlg)
	}

	hackThePlanet := func() {
		hackGen++
		gen := hackGen
		go func() {
			for i := 0; i < 12; i++ {
				select {
				case <-s.Done():
					return
				case <-time.After(180 * time.Millisecond):
				}
				odd := i%2 == 1
				s.Update(func() {
					if gen != hackGen {
						return
					}
					c := "$accent"
					if odd {
						c = "#ff2fbf"
					}
					wordmark.SetText("HACK THE PLANET! HACK THE PLANET!").SetColor(c)
				})
			}
			s.Update(func() {
				if gen != hackGen {
					return
				}
				wordmark.SetText("cfe").SetColor("$ink")
				setStatus("HACK THE PLANET.")
			})
		}()
	}

	daVinci := func() {
		if virusRunning {
			return
		}
		virusRunning = true
		bar := caution.Progress(0).W(140).Fixed(140)
		statusRow.Add(bar)
		setStatus("DA VINCI VIRUS DETECTED :: DISPATCHING FLU SHOT")
		go func() {
			for i := 0; i <= 24; i++ {
				select {
				case <-s.Done():
					return
				case <-time.After(110 * time.Millisecond):
				}
				v := float64(i) / 24
				s.Update(func() { bar.SetProgress(v) })
			}
			s.Update(func() {
				bar.Remove()
				virusRunning = false
				setStatus("DA VINCI PURGED :: TANKERS STABILIZED")
				flashAccess(true, "")
			})
		}()
	}

	toggleHidden := func() {
		showHidden = !showHidden
		rebuild()
		persist()
	}
	toggleCRT := func() {
		crtOn = !crtOn
		applyCRT()
		persist()
	}

	var rebuildMenu func()
	rebuildMenu = func() {
		var themeItems []caution.MenuItem
		for i, t := range themes {
			if i > 0 && t.Neon && !themes[i-1].Neon {
				themeItems = append(themeItems, caution.MenuItem{Sep: true})
			}
			themeItems = append(themeItems, caution.MenuItem{Title: t.Name, OnPick: func() { applyTheme(t.Name) }})
		}
		dotfiles := "Show dotfiles"
		if showHidden {
			dotfiles = "Hide dotfiles"
		}
		s.SetMenu(
			caution.Menu{Title: "File", Items: []caution.MenuItem{
				{Title: "Back", Key: "[", OnPick: back},
				{Title: "Forward", Key: "]", OnPick: forward},
				{Title: "Up one level", Key: "u", OnPick: func() { nav(filepath.Dir(cur)) }},
				{Sep: true},
				{Title: "Home", Key: "shift+cmd+g", OnPick: func() { nav(home) }},
				{Title: "Root", Key: "shift+cmd+r", OnPick: func() { nav("/") }},
				{Sep: true},
				{Title: "Refresh", Key: "r", OnPick: func() { nav(cur) }},
			}},
			caution.Menu{Title: "View", Items: []caution.MenuItem{
				{Title: "Gibson", Key: "g", OnPick: func() {
					if gib != nil {
						gib.toggle()
					}
				}},
				{Sep: true},
				{Title: dotfiles, Key: "i", OnPick: func() {
					toggleHidden()
					rebuildMenu()
				}},
				{Title: "Theme", Items: themeItems},
				{Sep: true},
				{Title: "CRT effect: " + onoff(crtOn), Key: "e", OnPick: func() {
					toggleCRT()
					rebuildMenu()
				}},
				{Title: "Tube flicker: " + onoff(flickerOn), OnPick: func() {
					flickerOn = !flickerOn
					applyCRT()
					rebuildMenu()
					persist()
				}},
				{Sep: true},
				{Title: "Sound: " + onoff(soundOn), OnPick: func() {
					soundOn = !soundOn
					applySound()
					rebuildMenu()
					persist()
				}},
			}},
			caution.Menu{Title: "Help", Items: []caution.MenuItem{
				{Title: "Commands", OnPick: showHelp},
			}},
		)
	}

	runCmd := func(line string) {
		low := strings.ToLower(strings.TrimSpace(line))
		if low == "" {
			return
		}
		if t, ok := themeByName(low); ok {
			applyTheme(t.Name)
			return
		}
		switch low {
		case "crash override":
			applyTheme("DAEMON")
			setStatus("IDENTITY: DAEMON // WE KNOW WHO YOU ARE, MR. MURPHY")
			return
		case "hack the planet", "hack the planet!":
			hackThePlanet()
			return
		case "god", "love", "sex", "secret":
			flashAccess(false, "")
			setStatus("THE FOUR MOST COMMON PASSWORDS ARE NOT DIRECTIVES, JOEY")
			return
		case "mess with the best":
			setStatus("DIE LIKE THE REST.")
			return
		case "gibson":
			if gib != nil {
				gib.toggle()
			}
			flashAccess(true, "")
			setStatus("YOU'RE IN.")
			return
		case "rabbit", "da vinci", "davinci":
			daVinci()
			return
		}

		fields := strings.Fields(line)
		arg := ""
		if len(fields) > 1 {
			arg = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]))
		}
		switch strings.ToLower(fields[0]) {
		case "cd":
			if arg == "" {
				nav(home)
			} else {
				nav(resolve(arg))
			}
			return
		case "up":
			nav(filepath.Dir(cur))
			return
		case "home":
			nav(home)
			return
		case "root":
			nav("/")
			return
		case "ls", "refresh", "rescan":
			nav(cur)
			return
		case "pwd":
			setStatus(cur)
			return
		case "find", "filter", "grep":
			filter = strings.ToLower(arg)
			rebuild()
			setStatus("Filtering for \"" + arg + "\"")
			return
		case "clear":
			filter = ""
			rebuild()
			setStatus("Filter cleared")
			return
		case "hidden", "dotfiles":
			toggleHidden()
			rebuildMenu()
			return
		case "crt":
			toggleCRT()
			rebuildMenu()
			return
		case "help", "?":
			showHelp()
			return
		}
		if p := resolve(strings.TrimSpace(line)); func() bool {
			fi, err := os.Stat(p)
			return err == nil && fi.IsDir()
		}() {
			nav(p)
			return
		}
		setStatus("Unknown command: " + line + ". Type help for the list.")
	}

	table.RowsFunc(func(start, end int) [][]string {
		out := make([][]string, 0, max(0, end-start+1))
		for i := start; i <= end && i < len(rows); i++ {
			e := rows[i]
			mark, size, mode, mod, act, typ := "", "", e.mode.String(), "", "View", kindCell(e)
			if e.dir {
				mark, act = "›", "Open"
			}
			if e.name == ".." {
				mark, typ, mode, act = "↑", "Parent", "", "Open"
			}
			if !e.dir {
				size = human(e.size)
			}
			if !e.mod.IsZero() {
				mod = e.mod.Format("2006-01-02 15:04")
			}
			out = append(out, []string{mark, e.name, typ, size, mode, mod, act})
		}
		return out
	})
	table.OnRowSelectKey(func(key string, row int) {
		selKey = key
		showPreviewFor(key)
	})
	table.OnRowActivateKey(func(key string, row int) {
		activate(key, false)
	})
	table.OnSort(func(key string, asc bool) {
		switch key {
		case "name", "type", "size", "mod":
			sortKey, sortAsc = key, asc
		default:
			sortKey, sortAsc = "name", asc
		}
		rebuild()
	})
	table.OnCellActivate(func(row int, key, col, value string) {
		if col == "open" {
			activate(key, false)
		}
	})
	table.OnColResize(func(key string, width float64) {
		colW[key] = width
		persist()
	})
	table.Context(
		caution.ContextItem{Title: "Open", OnPick: func() { activate(selKey, false) }},
		caution.ContextItem{Title: "Hex dump", OnPick: func() {
			if e, ok := entryByName(selKey); ok && !e.dir {
				openViewer(e, true)
			}
		}},
		caution.ContextItem{Sep: true},
		caution.ContextItem{Title: "Refresh", OnPick: func() { nav(cur) }},
	)
	tree.OnRowToggle(func(key string, expanded bool) {
		if !expanded || strings.HasSuffix(key, "\x00") {
			return
		}
		dn := lookupD(key)
		if dn == nil {
			return
		}
		if !dn.loaded {
			if err := loadD(dn, key); err != nil {
				tree.Collapse(key)
				flashAccess(false, err.Error())
				return
			}
			refreshTree()
		}
	})
	tree.OnRowSelectKey(func(key string, row int) {
		if !strings.HasSuffix(key, "\x00") {
			nav(key)
		}
	})
	cmdField.OnCommit(func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		cmdField.ClearValue()
		runCmd(v)
	})
	s.OnKey("cmd+l", func() {
		if gib != nil && gib.isOpen() {
			gib.focusCmd()
		} else {
			cmdField.Focus()
		}
	})

	s.OnAux(func(button int) {
		switch button {
		case 4:
			back()
		case 5:
			forward()
		}
	})

	pathBox := round(caution.Panel().Bg("$panelInset").Border("$edgeSoft", 1).H(30).Fill(1).Clips(), true).Kids(
		pathLbl.Anchor(caution.A{Left: caution.Px(10), Right: caution.Px(10), CenterY: caution.Px(0)}))
	headRow.Kids(
		caution.HStack().Gap(8).Align("center").Kids(
			round(caution.Panel().Bg("$accent").W(10).H(10), true),
			wordmark),
		caution.Panel().W(6),
		caution.HStack().Gap(4).Align("center").Kids(backBtn, fwdBtn, upBtn),
		pathBox,
		caution.HStack().Gap(6).Align("center").Kids(homeBtn, scanBtn, gibBtn),
		clockSlot,
	)
	header := caution.Panel().Bg("$titlebar").Clips().WindowDrag().Dock("top").H(titlebarH).Kids(
		caution.Panel().Bg("$edgeSoft").H(1).
			Anchor(caution.A{Left: caution.Px(0), Right: caution.Px(0), Bottom: caution.Px(0)}),
		headRow)

	statusRow = caution.HStack().Gap(14).Align("center").Anchor(caution.A{
		Left: caution.Px(4), Right: caution.Px(4), Top: caution.Px(0), Bottom: caution.Px(0)}).Kids(
		statusLbl, caution.Panel().Fill(1), accessLbl, countsLbl)
	footer := caution.Panel().H(footerH).Dock("bottom").Kids(statusRow)
	cmdBar := caution.Panel().H(cmdBarH).Dock("bottom").Kids(
		caution.HStack().Gap(10).Align("center").Anchor(caution.A{
			Left: caution.Px(4), Right: caution.Px(4), Top: caution.Px(0), Bottom: caution.Px(0)}).Kids(
			mono("›", typeTitle, "$accent").Weight(700),
			cmdField,
			mono("⌘L", typeCaption, "$inkFaint")))

	feedCard := card("Gibson", caution.Panel().Kids(
		gibsonFeed,
		caution.Glass().HoverFill("#ffffff10").Tip("Fly this folder in 3D (⌘G)").Anchor(fullA(0)).
			OnPick(func(_, _ float64, _ *caution.Node) {
				if gib != nil {
					gib.enter()
				}
			})),
		mono("live", typeCaption, "$inkFaint"))
	sidebar := caution.DockPanel().DockGap(dockGap).Kids(
		feedCard.Dock("bottom").H(feedH),
		card("Folders", tree))
	filesCard := card("Files", table)
	previewCard := card("Preview", caution.DockPanel().Kids(
		caution.VStack().Pad(12).Gap(6).Dock("top").Kids(pvName, pvMeta),
		caution.Panel().Bg("$edgeSoft").H(1).Dock("top"),
		pvScroll))

	bodyHost := caution.Panel()
	var bodyNode *caution.Node
	tier := -1
	layout := func(t int, vw float64) {
		if t == tier {
			return
		}
		tier = t
		var next *caution.Node
		switch t {
		case tierSmall:
			next = caution.Panel()
			bodyHost.Add(next.Anchor(fullA(0)))
			next.Add(filesCard.Anchor(fullA(0)))
		case tierNormal:
			next = caution.HSplit().SplitPos(sidebarW).SplitMin(190, 380)
			bodyHost.Add(next.Anchor(fullA(0)))
			next.Add(sidebar)
			next.Add(filesCard)
		default:
			avail := vw - 2*contentPad - sidebarW - 12
			mid := caution.HSplit().SplitPos(max(380, avail*0.62)).SplitMin(380, 240)
			next = caution.HSplit().SplitPos(sidebarW).SplitMin(190, 640)
			bodyHost.Add(next.Anchor(fullA(0)))
			next.Add(sidebar)
			next.Add(mid)
			mid.Add(filesCard)
			mid.Add(previewCard)
		}
		if bodyNode != nil {
			bodyNode.Remove()
		}
		bodyNode = next
		clockW := 72.0
		if t == tierSmall {
			clockW = 0
		}
		clockSlot.W(clockW)
	}

	appPane = caution.DockPanel().Anchor(fullA(0)).Kids(
		header,
		caution.DockPanel().Pad(contentPad).DockGap(dockGap).Kids(footer, cmdBar, bodyHost))
	root = caution.Panel().Bg("$bg").Kids(appPane)

	vw, _ := s.Viewport()
	if vw < 100 {
		vw = float64(winW)
	}
	layout(tierFor(vw), vw)

	gib = newGibson(gibsonDeps{
		s:     s,
		root:  root,
		nav:   func(p string) bool { return nav(p) },
		view:  func(e entry, hex bool) { openViewer(e, hex) },
		cur:   func() string { return cur },
		ents:  func() []entry { return rows },
		theme: func() string { return themeName },
		onTarget: func(name string) {
			selKey = name
			table.SetSelectedKey(name)
			showPreviewFor(name)
		},
		crt:        crtState,
		cmd:        runCmd,
		fullscreen: func() bool { return fullscreen },
		soundOn:    func() bool { return soundOn && soundReady },
	})

	applySound = func() {
		switch {
		case !soundOn:
			s.SetSounds(map[string]string{})
			s.StopAll()
		case soundReady:
			s.PreloadSounds(sound.Preload()...)
			s.SetSounds(sound.Gestures())
			if gib.isOpen() {
				s.Loop(sound.Ambient())
			}
		default:
			go func() {
				sound.Warm()
				s.Update(func() {
					soundReady = true
					applySound()
				})
			}()
		}
	}
	applySound()
	s.OnResize(func(w, h float64) {
		layout(tierFor(w), w)
		if gib.isOpen() {
			gib.relayout()
		}
		if w >= 640 && h >= 480 {
			winW, winH = int(w), int(h)
			persist()
		}
	})

	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.Done():
				return
			case <-t.C:
				s.Update(func() {
					now := time.Now()
					clockLbl.SetText(now.Format("15:04"))
					dateLbl.SetText(now.Format("Mon 2 Jan"))
				})
			}
		}
	}()

	rebuildMenu()
	applyCRT()
	start := startDir
	if start == "" {
		start = home
	}
	for _, p := range []string{start, home, "/"} {
		if nav(p) {
			start = p
			break
		}
	}
	expandTo(start)
	tree.SetSelectedKey(start)
	setStatus("Ready. Type help for commands.")

	return root
}
