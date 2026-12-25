package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type entry struct {
	name  string
	fold  string
	dir   bool
	link  bool
	toDir bool
	size  int64
	mode  fs.FileMode
	mod   time.Time
}

func named(name string) entry { return entry{name: name, fold: strings.ToLower(name)} }

func (e entry) opensDir() bool { return e.dir || e.toDir }

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func readDir(path string) ([]entry, error) {
	des, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(des))
	for _, de := range des {
		e := named(de.Name())
		e.dir = de.IsDir()
		e.link = de.Type()&fs.ModeSymlink != 0
		if info, err := de.Info(); err == nil { // a failed stat degrades to zeros, not a failed listing
			e.size = info.Size()
			e.mode = info.Mode()
			e.mod = info.ModTime()
		}
		if e.link {
			e.toDir = isDir(filepath.Join(path, e.name))
		}
		out = append(out, e)
	}
	sortEntries(out, "name", true)
	return out, nil
}

func sortEntries(es []entry, key string, asc bool) {
	slices.SortStableFunc(es, func(a, b entry) int {
		if a.dir != b.dir {
			if a.dir {
				return -1
			}
			return 1
		}
		var c int
		switch key {
		case "size":
			c = cmp.Compare(a.size, b.size)
		case "mod":
			c = a.mod.Compare(b.mod)
		case "type":
			c = strings.Compare(extOf(a), extOf(b))
		default:
			c = strings.Compare(a.fold, b.fold)
		}
		if !asc {
			c = -c
		}
		return c
	})
}

func extOf(e entry) string {
	if e.dir {
		return ""
	}
	return strings.TrimPrefix(filepath.Ext(e.fold), ".")
}

func subfolders(path string) ([]string, error) {
	des, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, de := range des {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if de.IsDir() || de.Type()&fs.ModeSymlink != 0 && isDir(filepath.Join(path, name)) {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return names, nil
}

func firstNames(path string, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := f.Readdirnames(n)
	if err == io.EOF {
		err = nil
	}
	slices.Sort(names)
	return names, err
}

func typeCell(e entry) string {
	switch {
	case e.link:
		return "LINK"
	case e.dir:
		return "DIR"
	}
	if x := extOf(e); x != "" {
		if len(x) > 6 {
			x = x[:6]
		}
		return strings.ToUpper(x)
	}
	return "FILE"
}

func kindCell(e entry) string {
	switch {
	case e.link:
		return "Link"
	case e.dir:
		return "Folder"
	}
	if x := extOf(e); x != "" {
		return typeCell(e)
	}
	return "File"
}

func human(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

var errNotRegular = errors.New("not a regular file")

func readCap(path string, capN int) ([]byte, bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	if !fi.Mode().IsRegular() {
		return nil, false, &fs.PathError{Op: "read", Path: path, Err: errNotRegular}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	buf := make([]byte, capN+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, false, err
	}
	if n > capN {
		return buf[:capN], true, nil
	}
	return buf[:n], false, nil
}

func isText(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	trim := b
	// tolerate a UTF-8 rune chopped off by readCap's byte limit
	for len(trim) > 0 && !utf8.Valid(trim) {
		trim = trim[:len(trim)-1]
		if len(b)-len(trim) > 3 {
			return false
		}
	}
	ctl := 0
	for _, r := range string(trim) {
		if r < 0x20 && r != '\n' && r != '\r' && r != '\t' {
			ctl++
		}
	}
	return ctl*100 < len(trim)+1
}

func hexDump(b []byte, width int) string {
	var sb strings.Builder
	for off := 0; off < len(b); off += width {
		end := min(off+width, len(b))
		fmt.Fprintf(&sb, "%06X  ", off)
		for i := off; i < off+width; i++ {
			if i < end {
				fmt.Fprintf(&sb, "%02X ", b[i])
			} else {
				sb.WriteString("   ")
			}
			if (i-off)%8 == 7 {
				sb.WriteByte(' ')
			}
		}
		sb.WriteByte(' ')
		for i := off; i < end; i++ {
			c := b[i]
			if c < 0x20 || c > 0x7e {
				c = '.'
			}
			sb.WriteByte(c)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// clipLines caps a preview by line count and width
func clipLines(s string, maxLines, maxCols int) string {
	lines := strings.Split(s, "\n")
	clipped := false
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		clipped = true
	}
	for i, l := range lines {
		if utf8.RuneCountInString(l) > maxCols {
			r := []rune(l)
			lines[i] = string(r[:maxCols]) + "…"
		}
		lines[i] = strings.ReplaceAll(lines[i], "\t", "    ")
	}
	out := strings.Join(lines, "\n")
	if clipped {
		out += "\n…"
	}
	return out
}
