package tui

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/fgrosse/folio/internal/portfolio"
)

// salePlanRow lays out a row of the plan of a sale: the day the lot was acquired, the shares to sell
// of it, what they bring in, the tax on their gain and what is left in euros.
const salePlanRow = "%-10s  %8s  %12s  %11s  %12s"

// salePlanLines says how to sell shares of symbol so that what they bring in comes to target euros
// after the tax on their gain, as the dialog that plans a sale shows it: the rate of the dollar and
// the price of a share the plan is made at, a row for every lot it sells, oldest first, and what they
// come to together. The money comes in dollars and is taxed in dollars, so only what is left after
// the tax is in euros.
//
// What the plan cannot be made without, it says in an error rather than plan with a zero in its
// place.
func salePlanLines(p Portfolio, symbol, target string) ([]string, error) {
	exchange, hasRate := p.Quotes[portfolio.EURRateSymbol]
	quote, hasQuote := p.Quotes[symbol]
	rate, price, gainsTax := exchange.Price, quote.Price, p.GainsTaxRate.Decimal

	euros, err := decimal.NewFromString(target)
	switch {
	case !hasShares(p.Lots, symbol):
		return nil, fmt.Errorf("no shares of %s left to sell", symbol)
	case !hasQuote:
		return nil, fmt.Errorf("no price of %s yet", symbol)
	case !hasRate:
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
		fmt.Sprintf(salePlanRow, "Acquired", "Shares", "Proceeds", "Tax", "Net"),
	}

	var shares, proceeds, tax decimal.Decimal
	var uncosted bool
	for _, sale := range plan.Sales {
		shares = shares.Add(sale.Shares)
		proceeds = proceeds.Add(sale.Proceeds)
		tax = tax.Add(sale.Tax)

		saleTax := portfolio.FormatUSD(sale.Tax)
		if sale.Lot.Cost.IsZero() {
			saleTax += "*"
			uncosted = true
		}

		lines = append(lines, fmt.Sprintf(salePlanRow,
			sale.Lot.Acquired.Format(time.DateOnly),
			sale.Shares,
			portfolio.FormatUSD(sale.Proceeds),
			saleTax,
			portfolio.FormatEUR(sale.Net().Mul(rate)),
		))
	}

	// Short of the target, the plan sells all there is, and the summary says that it is not enough.
	summary := "Sell %s %s for %s, %s after %s of tax"
	if !plan.Reached {
		summary = "All %s %s sell for %s, only %s after %s of tax"
	}
	lines = append(lines, "", fmt.Sprintf(summary,
		shares, symbol, portfolio.FormatUSD(proceeds), portfolio.FormatEUR(plan.Net.Mul(rate)), portfolio.FormatUSD(tax)))
	if uncosted {
		lines = append(lines, "* cost not known, taxed as if all of it were gain")
	}

	return lines, nil
}

// hasShares reports whether any of lots has shares of symbol left to sell.
func hasShares(lots []portfolio.Lot, symbol string) bool {
	for _, lot := range lots {
		if lot.Symbol == symbol && lot.Remaining().IsPositive() {
			return true
		}
	}

	return false
}
