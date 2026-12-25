package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

const newVisit = -1

type explorer struct {
	home string
	cur  string

	entries []entry
	rows    []entry

	showHidden bool
	filter     string
	sortKey    string
	sortAsc    bool
	sel        string

	history []string
	histIdx int
}

func newExplorer(home string, showHidden bool) *explorer {
	return &explorer{home: home, cur: "/", showHidden: showHidden, sortKey: "name", sortAsc: true, histIdx: -1}
}

func (x *explorer) show(path string, ents []entry, at int) {
	x.cur = path
	switch {
	case at != newVisit:
		x.histIdx = at
	case x.histIdx < 0 || x.history[x.histIdx] != path:
		x.history = append(x.history[:x.histIdx+1], path)
		x.histIdx = len(x.history) - 1
	}
	x.entries, x.filter, x.sel = ents, "", ""
	x.rebuild()
}

func (x *explorer) rebuild() {
	list := make([]entry, 0, len(x.entries)+1)
	if x.cur != "/" {
		list = append(list, entry{name: "..", dir: true})
	}
	first := len(list)
	for _, e := range x.entries {
		if !x.showHidden && strings.HasPrefix(e.name, ".") {
			continue
		}
		if x.filter != "" && !strings.Contains(e.fold, x.filter) {
			continue
		}
		list = append(list, e)
	}
	if x.sortKey != "name" || !x.sortAsc { // entries arrive in name order
		sortEntries(list[first:], x.sortKey, x.sortAsc)
	}
	x.rows = list
}

func (x *explorer) setFilter(q string) {
	x.filter = strings.ToLower(q)
	x.rebuild()
}

func (x *explorer) sortBy(key string, asc bool) {
	switch key {
	case "name", "type", "size", "mod":
	default:
		key = "name"
	}
	x.sortKey, x.sortAsc = key, asc
	x.rebuild()
}

func (x *explorer) toggleHidden() {
	x.showHidden = !x.showHidden
	x.rebuild()
}

func (x *explorer) entry(name string) (entry, bool) {
	for _, e := range x.rows {
		if e.name == name {
			return e, true
		}
	}
	return entry{}, false
}

func (x *explorer) parent() string { return filepath.Dir(x.cur) }

func (x *explorer) resolve(p string) string {
	p = strings.TrimSpace(p)
	switch {
	case p == "~":
		return x.home
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(x.home, p[2:])
	case filepath.IsAbs(p):
		return filepath.Clean(p)
	}
	return filepath.Join(x.cur, p)
}

func (x *explorer) summary() string {
	nd, nf, sz := 0, 0, int64(0)
	for _, e := range x.rows {
		switch {
		case e.name == "..":
		case e.dir:
			nd++
		default:
			nf++
			sz += e.size
		}
	}
	c := fmt.Sprintf("%s · %s · %s", plural(nd, "folder", "folders"), plural(nf, "file", "files"), human(sz))
	if x.filter != "" {
		c = fmt.Sprintf("matching \"%s\" · %s", x.filter, c)
	}
	return c
}

func rowCells(e entry) []string {
	mark, size, mode, mod, act, kind := "", "", e.mode.String(), "", "View", kindCell(e)
	if e.opensDir() {
		mark, act = "›", "Open"
	}
	if e.name == ".." {
		mark, kind, mode = "↑", "Parent", ""
	}
	if !e.dir {
		size = human(e.size)
	}
	if !e.mod.IsZero() {
		mod = modStamp(e)
	}
	return []string{mark, e.name, kind, size, mode, mod, act}
}
