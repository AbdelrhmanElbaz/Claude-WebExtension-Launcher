package gui

import (
	"strings"
	"unicode"
)

func isRTLRune(r rune) bool {
	return unicode.Is(unicode.Arabic, r) || unicode.Is(unicode.Hebrew, r) ||
		unicode.Is(unicode.Syriac, r) || unicode.Is(unicode.Thaana, r)
}

// firstLetterRTL reports whether the first letter of s is in a right-to-left script
// (false when there's no letter at all).
func firstLetterRTL(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return isRTLRune(r)
		}
	}
	return false
}

// dirText prepares a one-line title for a label. Fyne draws a label left to right and
// ignores the Unicode direction marks: each run of Arabic is shaped right to left, but
// the runs themselves are put in reading order from the left. So when the first letter
// is Arabic (or Hebrew...), the order of the runs is reversed here, and the line then
// reads from the right, as it should: "رفع المشروع على GitHub وإعداد الـ Setup" is
// drawn as "Setup | وإعداد الـ | GitHub | رفع المشروع على". A line starting with a
// Latin letter is left as it is.
func dirText(s string) string {
	if !firstLetterRTL(s) {
		return s
	}
	words := strings.Fields(s)
	// A word's side is that of its first letter; words without letters (numbers,
	// punctuation) go with the word before them.
	var runs []string
	var side []bool // true: right-to-left
	cur := true
	for i, w := range words {
		hasLetter := false
		for _, r := range w {
			if unicode.IsLetter(r) {
				cur, hasLetter = isRTLRune(r), true
				break
			}
		}
		if !hasLetter && i == 0 {
			cur = true
		}
		if n := len(runs); n > 0 && side[n-1] == cur {
			runs[n-1] += " " + w
		} else {
			runs = append(runs, w)
			side = append(side, cur)
		}
	}
	for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
		runs[i], runs[j] = runs[j], runs[i]
	}
	return strings.Join(runs, " ")
}
