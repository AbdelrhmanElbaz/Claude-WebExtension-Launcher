package gui

import "unicode"

// dirText returns s forced to the direction of its first letter: right-to-left when
// that's Arabic (or another RTL script), left-to-right otherwise. Text with no letters
// is returned as it is. (Fyne has no per-label direction: see notes_direction.go.)
func dirText(s string) string {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.Is(unicode.Arabic, r) || unicode.Is(unicode.Hebrew, r) ||
			unicode.Is(unicode.Syriac, r) || unicode.Is(unicode.Thaana, r) {
			return string(rle) + s + string(pdf)
		}
		return string(lre) + s + string(pdf)
	}
	return s
}
