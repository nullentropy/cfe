package main

import (
	"strings"
	"time"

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

func (a *app) runCmd(line string) {
	line = strings.TrimSpace(line)
	low := strings.ToLower(line)
	if low == "" {
		return
	}
	if t, ok := themeByName(low); ok {
		a.applyTheme(t.Name)
		return
	}
	switch low {
	case "crash override":
		a.applyTheme("DAEMON")
		a.setStatus("IDENTITY: DAEMON // WE KNOW WHO YOU ARE, MR. MURPHY")
		return
	case "hack the planet", "hack the planet!":
		a.hackThePlanet()
		return
	case "god", "love", "sex", "secret":
		a.flashAccess(false, "")
		a.setStatus("THE FOUR MOST COMMON PASSWORDS ARE NOT DIRECTIVES, JOEY")
		return
	case "mess with the best":
		a.setStatus("DIE LIKE THE REST.")
		return
	case "gibson":
		a.gib.toggle()
		a.flashAccess(true, "")
		a.setStatus("YOU'RE IN.")
		return
	case "rabbit", "da vinci", "davinci":
		a.daVinci()
		return
	}

	verb, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	switch strings.ToLower(verb) {
	case "cd":
		if arg == "" {
			a.goHome()
		} else {
			a.visit(a.x.resolve(arg))
		}
	case "up":
		a.up()
	case "home":
		a.goHome()
	case "root":
		a.visit("/")
	case "ls", "refresh", "rescan":
		a.refresh()
	case "pwd":
		a.setStatus(a.x.cur)
	case "find", "filter", "grep":
		a.x.setFilter(arg)
		a.renderRows()
		a.setStatus("Filtering for \"" + arg + "\"")
	case "clear":
		a.x.setFilter("")
		a.renderRows()
		a.setStatus("Filter cleared")
	case "hidden", "dotfiles":
		a.toggleHidden()
	case "crt":
		a.toggleCRT()
	case "help", "?":
		a.showHelp()
	default:
		a.openIfFolder(line)
	}
}

func (a *app) openIfFolder(line string) {
	path := a.x.resolve(line)
	asked := a.nav.gen
	go func() {
		folder := isDir(path)
		a.post(func() {
			switch {
			case asked != a.nav.gen:
			case folder:
				a.visit(path)
			default:
				a.setStatus("Unknown command: " + line + ". Type help for the list.")
			}
		})
	}()
}

func (a *app) toggleHidden() {
	a.x.toggleHidden()
	a.renderRows()
	a.rebuildMenu()
	a.persist()
}

func (a *app) toggleCRT() {
	a.pf.CRT = !a.pf.CRT
	a.applyCRT()
	a.rebuildMenu()
	a.persist()
}

func (a *app) toggleFlicker() {
	a.pf.Flicker = !a.pf.Flicker
	a.applyCRT()
	a.rebuildMenu()
	a.persist()
}

func (a *app) toggleSound() {
	a.pf.Sound = !a.pf.Sound
	a.applySound()
	a.rebuildMenu()
	a.persist()
}

func (a *app) rebuildMenu() {
	var themeItems []caution.MenuItem
	for i, t := range themes {
		if i > 0 && t.Neon && !themes[i-1].Neon {
			themeItems = append(themeItems, caution.MenuItem{Sep: true})
		}
		themeItems = append(themeItems, caution.MenuItem{Title: t.Name, OnPick: func() { a.applyTheme(t.Name) }})
	}
	dotfiles := "Show dotfiles"
	if a.x.showHidden {
		dotfiles = "Hide dotfiles"
	}
	a.s.SetMenu(
		caution.Menu{Title: "File", Items: []caution.MenuItem{
			{Title: "Back", Shortcut: "[", OnPick: a.back},
			{Title: "Forward", Shortcut: "]", OnPick: a.forward},
			{Title: "Up one level", Shortcut: "u", OnPick: a.up},
			{Sep: true},
			{Title: "Home", Shortcut: "shift+cmd+g", OnPick: a.goHome},
			{Title: "Root", Shortcut: "shift+cmd+r", OnPick: func() { a.visit("/") }},
			{Sep: true},
			{Title: "Refresh", Shortcut: "r", OnPick: a.refresh},
		}},
		caution.Menu{Title: "View", Items: []caution.MenuItem{
			{Title: "Gibson", Shortcut: "g", OnPick: func() { a.gib.toggle() }},
			{Sep: true},
			{Title: dotfiles, Shortcut: "i", OnPick: a.toggleHidden},
			{Title: "Theme", Items: themeItems},
			{Sep: true},
			{Title: "CRT effect: " + onoff(a.pf.CRT), Shortcut: "e", OnPick: a.toggleCRT},
			{Title: "Tube flicker: " + onoff(a.pf.Flicker), OnPick: a.toggleFlicker},
			{Sep: true},
			{Title: "Sound: " + onoff(a.pf.Sound), OnPick: a.toggleSound},
		}},
		caution.Menu{Title: "Help", Items: []caution.MenuItem{
			{Title: "Commands", OnPick: a.showHelp},
		}},
	)
}

func (a *app) showHelp() {
	dlg := caution.Dialog("Commands").CardSize(620, 560)
	dlg.OnDismiss(func() { dlg.Remove() })
	dlg.Kids(caution.Scroll().Anchor(fullA(0)).Kids(
		mono(helpText, typeBody, "$ink").Wrap().Selectable().
			Anchor(caution.A{Left: caution.Px(18), Top: caution.Px(14), Right: caution.Px(18)})))
	a.root.Add(dlg)
}

func (a *app) hackThePlanet() {
	a.hackGen++
	gen := a.hackGen
	go func() {
		for i := 0; i < 12; i++ {
			select {
			case <-a.s.Done():
				return
			case <-time.After(180 * time.Millisecond):
			}
			odd := i%2 == 1
			a.post(func() {
				if gen != a.hackGen {
					return
				}
				c := "$accent"
				if odd {
					c = "#ff2fbf"
				}
				a.wordmark.SetText("HACK THE PLANET! HACK THE PLANET!").Color(c)
			})
		}
		a.post(func() {
			if gen != a.hackGen {
				return
			}
			a.wordmark.SetText("cfe").Color("$ink")
			a.setStatus("HACK THE PLANET.")
		})
	}()
}

func (a *app) daVinci() {
	if a.virusRunning {
		return
	}
	a.virusRunning = true
	bar := caution.Progress(0).Width(140).Fixed(140)
	a.statusRow.Add(bar)
	a.setStatus("DA VINCI VIRUS DETECTED :: DISPATCHING FLU SHOT")
	go func() {
		for i := 0; i <= 24; i++ {
			select {
			case <-a.s.Done():
				return
			case <-time.After(110 * time.Millisecond):
			}
			v := float64(i) / 24
			a.post(func() { bar.SetValue(v) })
		}
		a.post(func() {
			bar.Remove()
			a.virusRunning = false
			a.setStatus("DA VINCI PURGED :: TANKERS STABILIZED")
			a.flashAccess(true, "")
		})
	}()
}
