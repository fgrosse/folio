package tui

import (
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
func salePlanLines(p Portfolio, symbol, target string) ([]string, error) {
	rate := p.Quotes[portfolio.EURRateSymbol].Price
	price := p.Quotes[symbol].Price
	gainsTax := p.GainsTaxRate.Decimal

	euros, err := decimal.NewFromString(target)
	if err != nil {
		return nil, err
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

	lines = append(lines, "", fmt.Sprintf("Sell %s %s for %s, %s after %s of tax",
		shares, symbol, portfolio.FormatUSD(proceeds), portfolio.FormatEUR(plan.Net.Mul(rate)), portfolio.FormatUSD(tax)))
	if uncosted {
		lines = append(lines, "* cost not known, taxed as if all of it were gain")
	}

	return lines, nil
}
