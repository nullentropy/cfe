package main

import (
	_ "embed"

	caution "github.com/nullentropy/caution"
)

//go:embed assets/fonts/Inter.ttf
var interFont []byte

//go:embed assets/fonts/JetBrainsMono.ttf
var monoFont []byte

func useFonts(s *caution.Session) {
	s.AddFontData("Inter", interFont)
	s.AddFontData("JetBrains Mono", monoFont)
	s.SetFonts("Inter", "JetBrains Mono")
}
