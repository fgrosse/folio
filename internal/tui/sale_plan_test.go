package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/shopspring/decimal"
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
// what is left of it in euros, down to the total, and how much of what is held of the stock that is.
// €1,500 are $1,630.44, which the 3 shares left of
// the first lot do not reach, so 2 of the second follow. Its cost is not known, so its shares are
// taxed as if all of what they sell for were gain, which a footnote says.
func TestSalePlanLines(t *testing.T) {
	lines, err := salePlanLines(planPortfolio(), "PANW", "1500", 10)
	require.NoError(t, err)

	assert.Equal(t, []string{
		"1 USD = 0.92 EUR · PANW at $396.25 · gains tax 26.4%",
		"",
		"Acquired      Shares      Proceeds          Tax           Net",
		"2026-01-15         3     $1,188.75       $12.77     €1,081.90",
		"2026-02-15         2       $792.50     $209.22*       €536.62",
		"",
		"Sell 5 PANW for $1,981.25, €1,618.52 after $221.99 of tax",
		"That is 5 of the 5.5 PANW you hold, 90.9%",
		"* cost not known, taxed as if all of it were gain",
	}, lines)
}

// TestSalePlanLines_Missing covers what a plan cannot be made without, which it says rather than
// plan with a zero in its place: shares of the stock that are left to sell and a price of one, the
// rate of the dollar in euros, neither of which is any use at zero, the rate the gain is taxed at, and a target that is an amount.
func TestSalePlanLines_Missing(t *testing.T) {
	cases := map[string]struct {
		change   func(p *Portfolio)
		symbol   string
		target   string
		expected string
	}{
		"no lots of the stock": {
			symbol: "AAPL", target: "1500",
			expected: "no shares of AAPL left to sell",
		},
		"all shares sold": {
			change: func(p *Portfolio) { p.Lots[0].Sold, p.Lots[1].Sold = p.Lots[0].Shares, p.Lots[1].Shares },
			symbol: "PANW", target: "1500",
			expected: "no shares of PANW left to sell",
		},
		"no price": {
			change: func(p *Portfolio) { delete(p.Quotes, "PANW") },
			symbol: "PANW", target: "1500",
			expected: "no price of PANW yet",
		},
		"no exchange rate": {
			change: func(p *Portfolio) { delete(p.Quotes, portfolio.EURRateSymbol) },
			symbol: "PANW", target: "1500",
			expected: "no rate of the dollar in euros yet",
		},
		"a price of nothing": {
			change: func(p *Portfolio) { p.Quotes["PANW"] = portfolio.Quote{Symbol: "PANW", Currency: "USD"} },
			symbol: "PANW", target: "1500",
			expected: "no price of PANW yet",
		},
		"a rate of nothing": {
			change: func(p *Portfolio) {
				p.Quotes[portfolio.EURRateSymbol] = portfolio.Quote{Symbol: portfolio.EURRateSymbol, Currency: "EUR"}
			},
			symbol: "PANW", target: "1500",
			expected: "no rate of the dollar in euros yet",
		},
		"no gains tax rate": {
			change: func(p *Portfolio) { p.GainsTaxRate = decimal.NullDecimal{} },
			symbol: "PANW", target: "1500",
			expected: "set gains-tax-rate in the configuration to plan after tax",
		},
		"a target that is no number": {
			symbol: "PANW", target: "lots",
			expected: `"lots" is not an amount of euros such as 10000`,
		},
		"a target of nothing": {
			symbol: "PANW", target: "0",
			expected: `"0" is not an amount of euros such as 10000`,
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := planPortfolio()
			if c.change != nil {
				c.change(&p)
			}

			_, err := salePlanLines(p, c.symbol, c.target, 10)
			assert.EqualError(t, err, c.expected)
		})
	}
}

// TestSalePlanLines_NotReached covers a target that all the shares there are to sell do not come
// to: the plan sells every one of them, and says that they leave less than the target.
func TestSalePlanLines_NotReached(t *testing.T) {
	lines, err := salePlanLines(planPortfolio(), "PANW", "5000", 10)
	require.NoError(t, err)

	assert.Contains(t, lines, "All 5.5 PANW sell for $2,179.38, only €1,752.67 after $274.30 of tax")
}

// TestSalesModel_PlanSale covers planning a sale from the Sales view: the add key opens a form that
// asks for the net amount in euros and the stock, which is filled in if the account holds only one,
// and the plan under it follows what is typed. While it is open the keyboard is the form's, and esc
// closes it again.
func TestSalesModel_PlanSale(t *testing.T) {
	store := new(MockStore)
	store.returns(planPortfolio())
	m := NewSalesModel(store, DefaultStyle())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.Update(runCmd(t, m.Init()))

	m.Update(keyPressed("a"))
	require.True(t, m.CapturesKeys())
	assert.Contains(t, ansi.Strip(m.View().Content), "Plan a sale")

	for _, key := range keysPressed("1500") {
		m.Update(key)
	}
	view := ansi.Strip(m.View().Content)
	assert.Contains(t, view, "Symbol     PANW")
	assert.Contains(t, view, "Sell 5 PANW for $1,981.25, €1,618.52 after $221.99 of tax")

	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Update(runCmd(t, cmd))
	assert.False(t, m.CapturesKeys())
	assert.NotContains(t, ansi.Strip(m.View().Content), "Plan a sale")
}

// TestSalesModel_PlanSaleHelp covers what the help says about planning a sale: the key that opens
// the form is among those of the view, and while it is open the help is the keys of the form.
func TestSalesModel_PlanSaleHelp(t *testing.T) {
	m, _ := newTestingSales(t)
	assert.Contains(t, ansi.Strip(m.View().Content), "a plan sale • o set order")

	m.Update(keyPressed("a"))
	view := ansi.Strip(m.View().Content)
	assert.Contains(t, view, "tab next field • esc close")
	assert.NotContains(t, view, "d delete")
}

// TestSalesModel_RenderPlan is the frame of the Sales view with a sale being planned: the form
// floats in front of the table, with the plan of what is typed under its fields, and the keys of the
// form are underneath.
func TestSalesModel_RenderPlan(t *testing.T) {
	store := new(MockStore)
	store.returns(planPortfolio())
	m := NewSalesModel(store, DefaultStyle())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.Update(runCmd(t, m.Init()))

	m.Update(keyPressed("a"))
	for _, key := range keysPressed("1500") {
		m.Update(key)
	}

	golden.RequireEqual(t, ansi.Strip(m.View().Content))
}

// TestSalesModel_PlanSaleOfSeveralStocks covers planning a sale in an account with shares of more
// than one stock: the form leaves the stock to the user, asks for it and names those there are, and
// takes it in capitals however it is typed.
func TestSalesModel_PlanSaleOfSeveralStocks(t *testing.T) {
	p := planPortfolio()
	p.Lots = append(p.Lots, portfolio.Lot{ID: 3, Symbol: "AAPL", Shares: dec("10"), Acquired: day("2025-05-02"), Cost: dec("180")})
	p.Quotes["AAPL"] = portfolio.Quote{Symbol: "AAPL", Price: dec("230"), Currency: "USD"}

	store := new(MockStore)
	store.returns(p)
	m := NewSalesModel(store, DefaultStyle())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.Update(runCmd(t, m.Init()))

	m.Update(keyPressed("a"))
	for _, key := range keysPressed("1500") {
		m.Update(key)
	}
	assert.Contains(t, ansi.Strip(m.View().Content), "Which stock to sell: PANW or AAPL?")

	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	for _, key := range keysPressed("panw") {
		m.Update(key)
	}
	assert.Contains(t, ansi.Strip(m.View().Content), "Sell 5 PANW for $1,981.25")
}

// TestSalesModel_PlanSalePaste covers a target that is pasted rather than typed, which arrives as a
// message of its own and not as key presses: the plan follows it all the same.
func TestSalesModel_PlanSalePaste(t *testing.T) {
	store := new(MockStore)
	store.returns(planPortfolio())
	m := NewSalesModel(store, DefaultStyle())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.Update(runCmd(t, m.Init()))

	m.Update(keyPressed("a"))
	m.Update(tea.PasteMsg{Content: "1500"})

	assert.Contains(t, ansi.Strip(m.View().Content), "Sell 5 PANW for $1,981.25")
}

// TestSalePlanLines_ManyLots covers a plan of more lots than there are rows for: the last row adds
// up the lots that do not fit, so that the plan stays as high as the window has room for and every
// share of it is still in a row. The two lots of a share each that come after the first two are
// such a row here.
func TestSalePlanLines_ManyLots(t *testing.T) {
	p := planPortfolio()
	p.Lots = append(p.Lots,
		portfolio.Lot{ID: 3, Symbol: "PANW", Shares: dec("1"), Acquired: day("2026-03-15"), Cost: dec("300")},
		portfolio.Lot{ID: 4, Symbol: "PANW", Shares: dec("1"), Acquired: day("2026-04-15"), Cost: dec("300")},
	)

	lines, err := salePlanLines(p, "PANW", "5000", 3)
	require.NoError(t, err)

	assert.Equal(t, []string{
		"2026-01-15         3     $1,188.75       $12.77     €1,081.90",
		"2026-02-15       2.5       $990.63     $261.53*       €670.77",
		"and 2 more         2       $792.50       $50.82       €682.35",
		"",
	}, lines[3:7])
}

// TestSalesModel_PlanSaleFitsWindow covers a plan of more lots than the window has room for: the
// form shows as many as fit and adds up the rest, so that it is no taller than the window and its
// totals are on screen, and it fits itself again when the window changes size.
func TestSalesModel_PlanSaleFitsWindow(t *testing.T) {
	p := planPortfolio()
	p.Lots = append(p.Lots,
		portfolio.Lot{ID: 3, Symbol: "PANW", Shares: dec("1"), Acquired: day("2026-03-15"), Cost: dec("300")},
		portfolio.Lot{ID: 4, Symbol: "PANW", Shares: dec("1"), Acquired: day("2026-04-15"), Cost: dec("300")},
	)

	store := new(MockStore)
	store.returns(p)
	m := NewSalesModel(store, DefaultStyle())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(runCmd(t, m.Init()))

	m.Update(keyPressed("a"))
	for _, key := range keysPressed("5000") {
		m.Update(key)
	}
	view := ansi.Strip(m.View().Content)
	assert.Contains(t, view, "2026-04-15")
	assert.NotContains(t, view, "more")

	m.Update(tea.WindowSizeMsg{Width: 100, Height: 17})
	view = ansi.Strip(m.View().Content)
	assert.LessOrEqual(t, strings.Count(view, "\n"), 17, "the frame should fit into the window")
	assert.Contains(t, view, "and 2 more")
	assert.Contains(t, view, "That is 7.5 of the 7.5 PANW you hold")
}
