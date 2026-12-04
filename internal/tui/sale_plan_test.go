package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fgrosse/folio/internal/portfolio"
)

// planPortfolio is the sold portfolio with a rate of the dollar in euros to plan a sale in.
func planPortfolio() Portfolio {
	p := soldPortfolio()
	p.Quotes[portfolio.EURRateSymbol] = portfolio.Quote{Symbol: portfolio.EURRateSymbol, Price: dec("0.92"), Currency: "EUR"}

	return p
}

// TestSalePlanLines covers what the plan of a sale says: the rate and the price it is made at, and
// then lot by lot, oldest first, the shares to sell, what they bring in, the tax on their gain and
// what is left of it in euros, down to the total. €1,500 are $1,630.44, which the 3 shares left of
// the first lot do not reach, so 2 of the second follow. Its cost is not known, so its shares are
// taxed as if all of what they sell for were gain, which a footnote says.
func TestSalePlanLines(t *testing.T) {
	lines, err := salePlanLines(planPortfolio(), "PANW", "1500")
	require.NoError(t, err)

	assert.Equal(t, []string{
		"1 USD = 0.92 EUR · PANW at $396.25 · gains tax 26.4%",
		"",
		"Acquired      Shares      Proceeds          Tax           Net",
		"2026-01-15         3     $1,188.75       $12.77     €1,081.90",
		"2026-02-15         2       $792.50     $209.22*       €536.62",
		"",
		"Sell 5 PANW for $1,981.25, €1,618.52 after $221.99 of tax",
		"* cost not known, taxed as if all of it were gain",
	}, lines)
}
