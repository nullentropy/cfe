package main

import (
	"path/filepath"
	"slices"
	"strings"

	caution "github.com/nullentropy/caution"
)

const unloadedMark = "\x00"

type folderNode struct {
	name   string
	loaded bool
	kids   []*folderNode
}

type folderTree struct{ root folderNode }

func segments(path string) []string {
	path = strings.Trim(filepath.ToSlash(path), "/")
	if path == "" || path == "." {
		return nil
	}
	return strings.Split(path, "/")
}

func (t *folderTree) find(path string) *folderNode {
	n := &t.root
	for _, seg := range segments(path) {
		i := slices.IndexFunc(n.kids, func(k *folderNode) bool { return k.name == seg })
		if i < 0 {
			return nil
		}
		n = n.kids[i]
	}
	return n
}

func (t *folderTree) fill(path string, names []string) bool {
	n := t.find(path)
	if n == nil {
		return false
	}
	n.kids = make([]*folderNode, len(names))
	for i, name := range names {
		n.kids[i] = &folderNode{name: name}
	}
	n.loaded = true
	return true
}

func (t *folderTree) items() []caution.TreeItem {
	return []caution.TreeItem{{Key: "/", Cells: []string{"/"}, Kids: t.root.items("/")}}
}

func (n *folderNode) items(path string) []caution.TreeItem {
	items := make([]caution.TreeItem, 0, len(n.kids))
	for _, k := range n.kids {
		p := filepath.Join(path, k.name)
		it := caution.TreeItem{Key: p, Cells: []string{k.name}}
		if k.loaded {
			it.Kids = k.items(p)
		} else {
			it.Kids = []caution.TreeItem{{Key: p + unloadedMark, Cells: []string{"…"}}}
		}
		items = append(items, it)
	}
	return items
}

type folderLevel struct {
	path  string
	names []string
}

func folderChain(root, path string) []folderLevel {
	names, err := subfolders(root)
	if err != nil {
		return nil
	}
	chain := []folderLevel{{root, names}}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return chain
	}
	p := root
	for _, seg := range segments(rel) {
		if !slices.Contains(names, seg) {
			break
		}
		p = filepath.Join(p, seg)
		if names, err = subfolders(p); err != nil {
			break
		}
		chain = append(chain, folderLevel{p, names})
	}
	return chain
}
