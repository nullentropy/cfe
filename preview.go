package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	previewCap     = 4096
	previewNames   = 40
	viewerCap      = 64 << 10
	viewerHexCap   = 8 << 10
	modStampLayout = "2006-01-02 15:04"
)

type preview struct {
	meta string
	body string
	tone string
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func modStamp(e entry) string {
	if e.mod.IsZero() {
		return "unknown"
	}
	return e.mod.Format(modStampLayout)
}

func metaOf(e entry) string {
	if e.opensDir() {
		return fmt.Sprintf("%s · %s\n%s", kindCell(e), modStamp(e), e.mode.String())
	}
	return fmt.Sprintf("%s · %s · %s\n%s", kindCell(e), human(e.size), modStamp(e), e.mode.String())
}

func previewOf(dir string, e entry) preview {
	full := filepath.Join(dir, e.name)
	p := preview{meta: metaOf(e)}
	if e.opensDir() {
		des, err := os.ReadDir(full)
		if err != nil {
			p.body, p.tone = "Can't read this folder.\n"+err.Error(), "$crit"
			return p
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s\n\n", plural(len(des), "item", "items"))
		for i, de := range des {
			if i >= previewNames {
				fmt.Fprintf(&b, "… and %d more\n", len(des)-i)
				break
			}
			name := de.Name()
			if de.IsDir() {
				name += "/"
			}
			fmt.Fprintf(&b, "%s\n", name)
		}
		p.body, p.tone = b.String(), "$ink"
		return p
	}
	data, trunc, err := readCap(full, previewCap)
	switch {
	case errors.Is(err, errNotRegular):
		p.body, p.tone = "Not a regular file, so there is nothing to preview.", "$inkFaint"
	case err != nil:
		p.body, p.tone = "Can't read this file.\n"+err.Error(), "$crit"
	case isText(data):
		p.body, p.tone = clipLines(string(data), 48, 160), "$ink"
		if trunc {
			p.body += "\n\n… open it to read the rest"
		}
	default:
		n := min(1024, len(data))
		p.body, p.tone = "Binary file. The first "+human(int64(n))+" as hex:\n\n"+hexDump(data[:n], 8), "$inkDim"
	}
	return p
}

func viewOf(dir string, e entry, forceHex bool) (meta, body string, err error) {
	full := filepath.Join(dir, e.name)
	data, trunc, err := readCap(full, viewerCap)
	if err != nil {
		return "", "", err
	}
	limit := "64 KB"
	if !forceHex && isText(data) {
		body = clipLines(string(data), 2000, 400)
	} else {
		if len(data) > viewerHexCap {
			data, trunc = data[:viewerHexCap], true
		}
		limit = "8 KB"
		body = hexDump(data, 16)
	}
	if trunc {
		body += "\n… truncated at " + limit
	}
	return fmt.Sprintf("%s · %s · %s", full, human(e.size), e.mode.String()), body, nil
}
