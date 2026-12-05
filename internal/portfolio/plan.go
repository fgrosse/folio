package portfolio

import (
	"slices"

	"github.com/shopspring/decimal"
)

// A SalePlan is what selling shares would bring in after tax, before any of them are sold: the sales
// it takes, lot by lot, to have a net amount of money in hand. It is a calculation, not a record,
// and nothing of it is saved.
type SalePlan struct {
	Sales []PlannedSale

	// Net is what the sales come to after the tax on their gain.
	Net decimal.Decimal

	// Reached is whether Net comes to the target the plan was made for. It does not if the lots
	// do not have enough shares to sell.
	Reached bool
}

// A PlannedSale is shares of one lot that a SalePlan sells, at the price of the plan.
type PlannedSale struct {
	Lot    Lot
	Shares decimal.Decimal

	// Proceeds is what the shares sell for, not rounded to the cent: a broker rounds what the
	// shares of the whole order sell for, and the shares of a lot rounded on their own could add up
	// to a cent more than that. Tax is the tax on their gain, to the cent, since every lot is taxed
	// on its own gain.
	Proceeds decimal.Decimal
	Tax      decimal.Decimal
}

// Net is what the sale leaves after the tax on its gain.
func (s PlannedSale) Net() decimal.Decimal {
	return s.Proceeds.Sub(s.Tax)
}

// PlanSale plans selling shares of symbol at price until what they bring in, less the tax on their
// gain at rate in percent, comes to target. It sells whole shares, since most brokers sell no
// fraction of one, and so the plan ends up a little over the target rather than short of it. The
// oldest lot goes first: first in, first out is how the tax office counts the shares of a sale in
// many countries. The shares are whole in all, as an order is, not in every lot: a lot of a fraction
// of a share is sold to the end, and the next makes the order whole again.
//
// A lot whose cost is not known is taxed as if all its shares sell for were gain, which is the most
// they can be taxed, so that the plan does not come up short.
func PlanSale(lots []Lot, symbol string, price, rate, target decimal.Decimal) SalePlan {
	lots = slices.SortedStableFunc(slices.Values(lots), func(a, b Lot) int {
		return a.Acquired.Compare(b.Acquired)
	})

	var plan SalePlan
	var sold decimal.Decimal // the shares of the plan so far, which the next lot makes whole
	for _, lot := range lots {
		if lot.Symbol != symbol || !lot.Remaining().IsPositive() {
			continue
		}

		// Once the target is reached, a lot sold to the end may still have left the order a fraction
		// of a share short of whole, which the next lot makes up for before the plan ends.
		need := decimal.Max(target.Sub(plan.Net), decimal.Zero)
		if need.IsZero() && sold.Equal(sold.Floor()) {
			break
		}

		sale := plannedSale(lot, sharesToNet(lot, sold, need, price, rate), price, rate)

		// The shares come from what a share nets before its tax is rounded to the cent. Rounded, a
		// share fewer can just reach the target as well.
		if fewer := sale.Shares.Sub(decimal.NewFromInt(1)); fewer.IsPositive() {
			if smaller := plannedSale(lot, fewer, price, rate); smaller.Net().GreaterThanOrEqual(need) {
				sale = smaller
			}
		}

		plan.Sales = append(plan.Sales, sale)
		plan.Net = plan.Net.Add(sale.Net())
		sold = sold.Add(sale.Shares)
	}

	plan.Reached = plan.Net.GreaterThanOrEqual(target)

	return plan
}

// plannedSale is the sale of shares of lot at price, taxed at rate in percent.
func plannedSale(lot Lot, shares, price, rate decimal.Decimal) PlannedSale {
	gain := shares.Mul(price.Sub(lot.Cost))

	return PlannedSale{
		Lot:      lot,
		Shares:   shares,
		Proceeds: shares.Mul(price),
		Tax:      GainsTax(gain, rate),
	}
}

// sharesToNet is how many shares of lot it takes to net need at price, after the tax on their gain
// at rate in percent, or all that are left of it if those are not enough. They are as many as make
// the shares of the order whole, of which sold are sold from the lots before; with nothing left to
// need, that is only the fraction of a share that makes it whole. A share that nets nothing, which
// one of unknown cost does at a rate of 100%, gets nowhere however many are sold.
func sharesToNet(lot Lot, sold, need, price, rate decimal.Decimal) decimal.Decimal {
	order := sold.Ceil()
	if need.IsPositive() {
		perShare := netPerShare(lot, price, rate)
		if !perShare.IsPositive() {
			return lot.Remaining()
		}
		order = sold.Add(need.Div(perShare)).Ceil()
	}

	return decimal.Min(order.Sub(sold), lot.Remaining())
}

// netPerShare is what one share of lot leaves at price, after the tax on its gain at rate in
// percent. A share at a loss is taxed nothing, so it leaves its price. It is not rounded to the cent,
// which only the sum of the shares of a sale is.
func netPerShare(lot Lot, price, rate decimal.Decimal) decimal.Decimal {
	gain := decimal.Max(price.Sub(lot.Cost), decimal.Zero)
	return price.Sub(gain.Mul(rate).Div(hundred))
}
