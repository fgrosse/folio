package portfolio

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// An Order is what was sold in one go at the broker: shares of one stock on one day, from as many
// lots as it took. Each lot it sold from is a Sale of its own, since that is what has a cost, a gain
// and a tax, and the order is what they come to together. It is worked out from the sales that have
// its number and not stored by itself.
type Order struct {
	// Number is what the broker calls the order, or empty for a sale that no order was written down
	// for, which is an order by itself.
	Number string
	Sales  []Sale
}

// Orders groups sales by the number of their order, each order in the place of its first sale. A
// sale without a number is never grouped with another.
func Orders(sales []Sale) []Order {
	var orders []Order
	byNumber := make(map[string]int) // the index in orders of each number
	for _, sale := range sales {
		i, ok := byNumber[sale.Order]
		if !ok || sale.Order == "" {
			i = len(orders)
			byNumber[sale.Order] = i
			orders = append(orders, Order{Number: sale.Order})
		}

		orders[i].Sales = append(orders[i].Sales, sale)
	}

	return orders
}

// Validate says what keeps the sales from being one order: that they are of different stocks, or of
// different days. Their prices may differ, since a broker can fill an order in parts.
func (o Order) Validate() error {
	for _, sale := range o.Sales {
		first := o.Sales[0]
		switch {
		case sale.Symbol != first.Symbol:
			return fmt.Errorf("order %s sells %s, not %s", o.Number, first.Symbol, sale.Symbol)
		case !sale.Date.Equal(first.Date):
			return fmt.Errorf("order %s is of %s, not %s",
				o.Number, first.Date.Format(time.DateOnly), sale.Date.Format(time.DateOnly),
			)
		}
	}

	return nil
}

// Shares is how many shares the order sold, of all lots.
func (o Order) Shares() decimal.Decimal {
	var shares decimal.Decimal
	for _, sale := range o.Sales {
		shares = shares.Add(sale.Shares)
	}

	return shares
}

// Proceeds is what the order brought in.
func (o Order) Proceeds() decimal.Decimal {
	var proceeds decimal.Decimal
	for _, sale := range o.Sales {
		proceeds = proceeds.Add(sale.Proceeds())
	}

	return proceeds
}

// Price is what a share of the order sold for, on average if not all sold for the same.
func (o Order) Price() decimal.Decimal {
	shares := o.Shares()
	if shares.IsZero() {
		return decimal.Decimal{}
	}

	return o.Proceeds().Div(shares)
}

// Gain is how much of the proceeds is more than the shares cost, or less, as a negative gain. It is
// only known if the cost of every lot is.
func (o Order) Gain() (gain decimal.Decimal, known bool) {
	return o.sum(Sale.Gain)
}

// Tax is the tax that is due on the sales of the order at rate, in percent, each taxed on its own
// gain. Like the gain it is only known if the cost of every lot is.
func (o Order) Tax(rate decimal.Decimal) (tax decimal.Decimal, known bool) {
	return o.sum(func(sale Sale) (decimal.Decimal, bool) { return sale.Tax(rate) })
}

// sum adds up an amount of every sale, which is known only if it is known of all of them.
func (o Order) sum(amount func(Sale) (decimal.Decimal, bool)) (total decimal.Decimal, known bool) {
	for _, sale := range o.Sales {
		part, known := amount(sale)
		if !known {
			return decimal.Decimal{}, false
		}

		total = total.Add(part)
	}

	return total, true
}

// Lots is how many lots the order sold from. An order that was filled in parts can have several sales
// of the same one.
func (o Order) Lots() int {
	lots := make(map[int]bool)
	for _, sale := range o.Sales {
		lots[sale.LotID] = true
	}

	return len(lots)
}

// Cleared is whether the tax on every sale of the order is settled with the tax office.
func (o Order) Cleared() bool {
	for _, sale := range o.Sales {
		if !sale.Cleared {
			return false
		}
	}

	return true
}
