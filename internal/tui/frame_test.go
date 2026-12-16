package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestTableWidth covers how wide the table is in a window of a given width. It fills the window
// however wide that is, so that a terminal tiled to half of a wide screen has no empty band beside
// it, and stops shrinking at the narrowest width its columns fit in.
func TestTableWidth(t *testing.T) {
	cases := map[string]struct {
		terminalWidth int
		expected      int
	}{
		"a window narrower than the table": {terminalWidth: 60, expected: minTableWidth},
		"a window just wide enough":        {terminalWidth: minTableWidth + borderWidth, expected: minTableWidth},
		"a window of common width":         {terminalWidth: 100, expected: 98},
		"a wide window":                    {terminalWidth: 165, expected: 163},
		"an ultra-wide window":             {terminalWidth: 330, expected: 328},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.expected, tableWidth(c.terminalWidth))
		})
	}
}
