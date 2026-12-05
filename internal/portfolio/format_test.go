package portfolio

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestFormatUSD covers how an amount of money reads everywhere folio shows one: in dollars and
// always to the cent, with the thousands set apart, since an account value is a number of five or
// six digits that is otherwise hard to take in at a glance.
func TestFormatUSD(t *testing.T) {
	cases := map[string]struct {
		amount   string
		expected string
	}{
		"nothing":                    {amount: "0", expected: "$0.00"},
		"less than a dollar":         {amount: "0.5", expected: "$0.50"},
		"hundreds":                   {amount: "792.5", expected: "$792.50"},
		"thousands":                  {amount: "4359.09", expected: "$4,359.09"},
		"a round thousand":           {amount: "1000", expected: "$1,000.00"},
		"millions":                   {amount: "1234567.8", expected: "$1,234,567.80"},
		"rounded to the cent":        {amount: "12.345", expected: "$12.35"},
		"rounded up to a new digit":  {amount: "999.999", expected: "$1,000.00"},
		"an amount that is negative": {amount: "-1234.5", expected: "-$1,234.50"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.expected, FormatUSD(shares(c.amount)))
		})
	}
}

// TestFormatEUR covers how an amount of money reads in euros, which is the way it does in dollars
// but for the sign of the currency: a sale planned in euros sits next to its dollars, and the two
// read alike.
func TestFormatEUR(t *testing.T) {
	assert.Equal(t, "€1,234,567.80", FormatEUR(shares("1234567.8")))
	assert.Equal(t, "-€12.35", FormatEUR(shares("-12.345")))
}
