package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/shopspring/decimal"

	"github.com/fgrosse/folio/internal/portfolio"
)

// salePlanColumns lays out a row of the plan of a sale: the day the lot was acquired, the shares to
// sell of it, what they bring in, the tax on their gain and what is left in euros.
const salePlanColumns = "%-10s  %8s  %12s  %11s  %12s"

// salePlanLines says how to sell shares of symbol so that what they bring in comes to target euros
// after the tax on their gain, as the dialog that plans a sale shows it: the rate of the dollar and
// the price of a share the plan is made at, a row for every lot it sells, oldest first, what they
// come to together, and how much of the shares of the stock that are held the plan sells. The money
// comes in dollars and is taxed in dollars, so only what is left after the tax is in euros.
//
// The plan has at most maxRows rows of lots, so that it fits into the window. The last of them adds
// up the lots that do not fit, which keeps every share of the plan in a row and the totals under
// them on screen.
//
// What the plan cannot be made without, it says in an error rather than plan with a zero in its
// place. A price or a rate of zero, which a source of quotes can answer, is no better than none.
func salePlanLines(p Portfolio, symbol, target string, maxRows int) ([]string, error) {
	exchange, hasRate := p.Quotes[portfolio.EURRateSymbol]
	quote, hasQuote := p.Quotes[symbol]
	rate, price, gainsTax := exchange.Price, quote.Price, p.GainsTaxRate.Decimal

	held := heldShares(p.Lots, symbol)
	euros, err := decimal.NewFromString(target)
	switch {
	case !held.IsPositive():
		return nil, fmt.Errorf("no shares of %s left to sell", symbol)
	case !hasQuote || !price.IsPositive():
		return nil, fmt.Errorf("no price of %s yet", symbol)
	case !hasRate || !rate.IsPositive():
		return nil, errors.New("no rate of the dollar in euros yet")
	case !p.GainsTaxRate.Valid:
		return nil, fmt.Errorf("set %s in the configuration to plan after tax", portfolio.GainsTaxRateKey)
	case err != nil || !euros.IsPositive():
		return nil, fmt.Errorf("%q is not an amount of euros such as 10000", target)
	}

	// A target to the cent is one that rounding the proceeds and the tax of a sale to the cent
	// cannot make the plan miss, so the dollars are rounded up to one.
	plan := portfolio.PlanSale(p.Lots, symbol, price, gainsTax, euros.Div(rate).RoundCeil(2))

	lines := []string{
		fmt.Sprintf("1 USD = %s EUR · %s at %s · gains tax %s%%", rate, symbol, portfolio.FormatUSD(price), gainsTax),
		"",
		fmt.Sprintf(salePlanColumns, "Acquired", "Shares", "Proceeds", "Tax", "Net"),
	}

	// The rows that fit are one for every lot, and if they are not enough, the last of them is all
	// the rest. There is always one row at least, however small the window.
	shown := len(plan.Sales)
	if shown > maxRows {
		shown = max(maxRows, 2) - 1
	}

	var all, rest salePlanRow
	for i, sale := range plan.Sales {
		all.add(sale)
		if i >= shown {
			rest.add(sale)
			continue
		}

		var row salePlanRow
		row.add(sale)
		lines = append(lines, row.row(sale.Lot.Acquired.Format(time.DateOnly), rate))
	}
	if rest.lots > 0 {
		lines = append(lines, rest.row(fmt.Sprintf("and %d more", rest.lots), rate))
	}

	// Short of the target, the plan sells all there is, and the summary says that it is not enough.
	summary := "Sell %s %s for %s, %s after %s of tax"
	if !plan.Reached {
		summary = "All %s %s sell for %s, only %s after %s of tax"
	}
	lines = append(lines, "", fmt.Sprintf(summary,
		all.shares, symbol, portfolio.FormatUSD(all.proceeds), portfolio.FormatEUR(all.net.Mul(rate)), portfolio.FormatUSD(all.tax)))
	lines = append(lines, fmt.Sprintf("That is %s of the %s %s you hold, %s%%",
		all.shares, held, symbol, all.shares.Div(held).Mul(decimal.NewFromInt(100)).StringFixed(1)))
	if all.uncosted {
		lines = append(lines, "* cost not known, taxed as if all of it were gain")
	}

	return lines, nil
}

// heldShares adds up the shares of symbol that are left of lots: all there are to sell.
func heldShares(lots []portfolio.Lot, symbol string) decimal.Decimal {
	var held decimal.Decimal
	for _, lot := range lots {
		if lot.Symbol == symbol {
			held = held.Add(lot.Remaining())
		}
	}

	return held
}

// salePlanChrome is how many lines the form that plans a sale takes besides the rows of its lots: the
// border, the title and the fields, and of the plan the rate, the heading of the rows, the totals and
// the footnote, with the empty lines between them.
const salePlanChrome = 14

// salePlanFieldWidth is how many columns a field of the form that plans a sale takes: enough for an
// amount of euros and a symbol. The plan under the fields is wider, and the form is as wide as it.
const salePlanFieldWidth = 16

// openPlan opens the form that plans a sale: how much money it should leave after tax, in euros,
// and the stock to sell, which is filled in if the account has shares of only one left. What the
// plan is follows what is typed, under the fields, and the form saves nothing: a sale is recorded
// from its lot in the Holdings view once it is made, at the price it was made at.
func (m *SalesModel) openPlan() (tea.Model, tea.Cmd) {
	var symbol string
	if symbols := heldSymbols(m.portfolio.Lots); len(symbols) == 1 {
		symbol = symbols[0]
	}

	fields := []FormField{
		{Label: "Net (EUR)", Placeholder: "10000"},
		{Label: "Symbol", Value: symbol},
	}

	// The form is there to be read, so confirming it closes it as esc does.
	closePlan := func([]string) (tea.Msg, error) { return FormCanceledMsg{}, nil }

	m.plan = NewFormDialog("Plan a sale", fields, closePlan, salePlanFieldWidth, m.style)
	m.updatePlan()

	return m, m.plan.Init()
}

// updatePlan sets the plan under the fields of the open form to what they hold now, with as many rows
// of lots as fit into the view, or what the plan is missing. Before an amount is typed, the form says what it is for, and before a stock is, it
// asks which of those there are.
func (m *SalesModel) updatePlan() {
	if m.plan == nil {
		return
	}

	values := m.plan.Values()
	target, symbol := strings.TrimSpace(values[0]), strings.ToUpper(strings.TrimSpace(values[1]))
	if target == "" {
		m.plan.SetBody(m.style.Hint.Render("How much should the sale leave after tax?"))
		return
	}

	if symbol == "" {
		question := "Which stock to sell: " + strings.Join(heldSymbols(m.portfolio.Lots), " or ") + "?"
		m.plan.SetBody(m.style.Hint.Render(question))
		return
	}

	lines, err := salePlanLines(m.portfolio, symbol, target, m.height-salePlanChrome)
	if err != nil {
		m.plan.SetBody(m.style.Error.Render(err.Error()))
		return
	}

	m.plan.SetBody(strings.Join(lines, "\n"))
}

// heldSymbols returns the stocks that lots have shares of left, each once, in the order of the lots.
func heldSymbols(lots []portfolio.Lot) []string {
	var symbols []string
	for _, lot := range lots {
		if lot.Remaining().IsPositive() && !slices.Contains(symbols, lot.Symbol) {
			symbols = append(symbols, lot.Symbol)
		}
	}

	return symbols
}

// A salePlanRow adds up planned sales of one or more lots, for a row of the plan or its total.
type salePlanRow struct {
	lots                       int
	shares, proceeds, tax, net decimal.Decimal
	uncosted                   bool // a lot of unknown cost is among them, which is taxed as if all were gain
}

// add counts sale among the sales of the row.
func (r *salePlanRow) add(sale portfolio.PlannedSale) {
	r.lots++
	r.shares = r.shares.Add(sale.Shares)
	r.proceeds = r.proceeds.Add(sale.Proceeds)
	r.tax = r.tax.Add(sale.Tax)
	r.net = r.net.Add(sale.Net())
	r.uncosted = r.uncosted || sale.Lot.Cost.IsZero()
}

// row renders the row under label, with what is left after the tax in euros at rate. Its tax is
// marked if a lot of unknown cost is among its sales, for the footnote that says what that means.
func (r salePlanRow) row(label string, rate decimal.Decimal) string {
	tax := portfolio.FormatUSD(r.tax)
	if r.uncosted {
		tax += "*"
	}

	return fmt.Sprintf(salePlanColumns,
		label, r.shares, portfolio.FormatUSD(r.proceeds), tax, portfolio.FormatEUR(r.net.Mul(rate)))
}
