package lsp

import (
	"unicode/utf16"
	"unicode/utf8"
)

// Character returns the UTF-16 position of a byte column (1-based) in a line.
func Character(line string, col int) int {
	n := 0
	for i, r := range line {
		if i >= col-1 {
			break
		}
		n += utf16.RuneLen(r)
		if r == utf8.RuneError {
			n = n - utf16.RuneLen(r) + 1
		}
	}
	return n
}

// Column returns the byte column (1-based) of a UTF-16 position in a line.
func Column(line string, character int) int {
	n := 0
	for i, r := range line {
		if n >= character {
			return i + 1
		}
		if r == utf8.RuneError {
			n++
		} else {
			n += utf16.RuneLen(r)
		}
	}
	return len(line) + 1
}
