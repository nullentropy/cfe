package main

import (
	"errors"
	"path/filepath"
	"strings"

	caution "github.com/nullentropy/caution"
)

var errSuperseded = errors.New("a later open replaced this one")

func (a *app) open(path string, at int, done func(error)) {
	path = filepath.Clean(path)
	gen := a.nav.start()
	a.seeking, a.seekIdx = at != newVisit, at
	a.later(slowRead, func() {
		if a.nav.waitingOn(gen) {
			a.setStatus("Reading " + path + "…")
		}
	})
	go func() {
		ents, err := a.list(path)
		a.post(func() {
			switch {
			case !a.nav.land(gen):
				err = errSuperseded
			case err != nil:
				a.seeking = false
				a.flashAccess(false, err.Error())
			default:
				a.seeking = false
				a.show(path, ents, at)
			}
			if done != nil {
				done(err)
			}
		})
	}()
}

func (a *app) show(path string, ents []entry, at int) {
	a.x.show(path, ents, at)
	a.renderRows()
	a.pathLbl.SetText(path)
	a.table.SetSelectedKey("")
	a.showPreview("")
	a.tree.SetSelectedKey(path)
	a.setStatus(plural(len(ents), "item", "items") + " in " + filepath.Base(path))
	a.gib.load()
}

func (a *app) renderRows() {
	a.table.SetRowCount(len(a.x.rows))
	a.countsLbl.SetText(a.x.summary())
}

func (a *app) visit(path string) { a.open(path, newVisit, nil) }
func (a *app) up()               { a.visit(a.x.parent()) }
func (a *app) goHome()           { a.visit(a.x.home) }
func (a *app) refresh()          { a.visit(a.x.cur) }
func (a *app) back()             { a.step(-1) }
func (a *app) forward()          { a.step(1) }

func (a *app) step(d int) {
	from := a.x.histIdx
	if a.seeking {
		from = a.seekIdx
	}
	if i := from + d; i >= 0 && i < len(a.x.history) {
		a.open(a.x.history[i], i, nil)
	}
}

func (a *app) openFirst(paths ...string) {
	if len(paths) == 0 {
		return
	}
	a.open(paths[0], newVisit, func(err error) {
		switch {
		case err == nil:
			a.setStatus("Ready. Type help for commands.")
			a.reveal(paths[0])
		case !errors.Is(err, errSuperseded):
			a.openFirst(paths[1:]...)
		}
	})
}

func (a *app) fileTable() *caution.TableNode {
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
		if w, ok := a.pf.ColW[cols[i].Key]; ok {
			cols[i].Width, cols[i].Weight = w, 0
		}
	}
	t := caution.Table(cols, 0).RowKey(1)
	t.RowsFunc(func(start, end int) [][]string {
		rows := a.x.rows
		out := make([][]string, 0, max(0, end-start+1))
		for i := start; i <= end && i < len(rows); i++ {
			out = append(out, rowCells(rows[i]))
		}
		return out
	})
	t.OnRowSelectKey(func(_ int, key string) {
		a.x.sel = key
		a.showPreview(key)
	})
	t.OnRowActivateKey(func(_ int, key string) { a.activate(key) })
	t.OnSort(func(key string, asc bool) {
		a.x.sortBy(key, asc)
		a.renderRows()
	})
	t.OnCellActivate(func(_ int, key, col, _ string) {
		if col == "open" {
			a.activate(key)
		}
	})
	t.OnColResize(func(key string, width float64) {
		a.pf.ColW[key] = width
		a.persist()
	})
	t.Context(a.rowMenu()...)
	return t
}

func (a *app) rowMenu() []caution.ContextItem {
	return []caution.ContextItem{
		{Title: "Open", OnPickRow: func(_ int, key string) { a.activate(key) }},
		{Title: "Hex dump", OnPickRow: func(_ int, key string) { a.hexDump(key) }},
		{Sep: true},
		{Title: "Refresh", OnPick: a.refresh},
	}
}

func (a *app) activate(key string) {
	e, ok := a.x.entry(key)
	switch {
	case !ok:
	case e.opensDir():
		a.visit(filepath.Join(a.x.cur, e.name))
	default:
		a.view(a.x.cur, e, false)
	}
}

func (a *app) hexDump(key string) {
	if e, ok := a.x.entry(key); ok && !e.opensDir() {
		a.view(a.x.cur, e, true)
	}
}

func (a *app) target(name string) {
	a.x.sel = name
	a.table.SetSelectedKey(name)
	a.showPreview(name)
}

func (a *app) setPreviewBody(text, tone string) {
	a.pvScroll.Clear()
	a.pvScroll.Add(mono(text, 11.5, tone).Wrap().Selectable().
		Anchor(caution.A{Left: caution.Px(12), Top: caution.Px(10), Right: caution.Px(12)}))
}

func (a *app) showPreview(key string) {
	if key == "" || key == ".." {
		a.previews.cancel()
		a.pvName.SetText("No selection")
		a.pvMeta.SetText("")
		a.setPreviewBody("Select a file to preview it.", "$inkFaint")
		return
	}
	e, ok := a.x.entry(key)
	if !ok {
		return
	}
	gen, dir := a.previews.start(), a.x.cur
	a.pvName.SetText(e.name)
	a.pvMeta.SetText(metaOf(e))
	a.later(slowRead, func() {
		if a.previews.waitingOn(gen) {
			a.setPreviewBody("Reading…", "$inkFaint")
		}
	})
	go func() {
		p := previewOf(dir, e)
		a.post(func() {
			if a.previews.land(gen) {
				a.setPreviewBody(p.body, p.tone)
			}
		})
	}()
}

func (a *app) view(dir string, e entry, forceHex bool) {
	gen := a.views.start()
	go func() {
		meta, body, err := viewOf(dir, e, forceHex)
		a.post(func() {
			switch {
			case !a.views.land(gen):
			case err != nil:
				a.flashAccess(false, err.Error())
			default:
				a.showFile(e.name, meta, body)
			}
		})
	}()
}

func (a *app) showFile(name, meta, body string) {
	dlg := caution.Dialog(name).CardSize(880, 580)
	dlg.OnDismiss(func() { dlg.Remove() })
	dlg.Kids(caution.Dock().Anchor(fullA(0)).Kids(
		caution.VStack().Pad(12).Dock("top").Kids(
			mono(meta, typeCaption, "$inkDim").Selectable()),
		caution.Scroll().Kids(
			mono(body, typeBody, "$ink").Wrap().Selectable().
				Anchor(caution.A{Left: caution.Px(14), Top: caution.Px(4), Right: caution.Px(14)})),
	))
	a.root.Add(dlg)
}

func (a *app) folderTreeView() *caution.TreeNode {
	t := caution.Tree([]caution.Col{{Key: "node", Title: "Name"}}, nil)
	t.OnRowToggle(func(key string, expanded bool) {
		if expanded && !strings.HasSuffix(key, unloadedMark) {
			a.loadFolder(key)
		}
	})
	t.OnRowSelectKey(func(_ int, key string) {
		if !strings.HasSuffix(key, unloadedMark) {
			a.visit(key)
		}
	})
	return t
}

func (a *app) unloaded(path string) bool {
	n := a.folders.find(path)
	return n != nil && !n.loaded
}

func (a *app) loadFolder(path string) {
	if !a.unloaded(path) {
		return
	}
	go func() {
		names, err := subfolders(path)
		a.post(func() {
			switch {
			case !a.unloaded(path):
			case err != nil:
				a.tree.Collapse(path)
				a.flashAccess(false, err.Error())
			default:
				a.folders.fill(path, names)
				a.tree.SetItems(a.folders.items())
			}
		})
	}()
}

func (a *app) reveal(path string) {
	go func() {
		chain := folderChain("/", path)
		a.post(func() {
			keys := make([]string, 0, len(chain))
			for _, level := range chain {
				a.folders.fill(level.path, level.names)
				keys = append(keys, level.path)
			}
			if len(keys) == 0 {
				return
			}
			a.tree.SetItems(a.folders.items())
			a.tree.Expand(keys...)
			a.tree.SetSelectedKey(a.x.cur)
		})
	}()
}
