package portfolio

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOrders covers which sales are one order: those with the same number, wherever they are in the
// list, in the place of the first of them. A sale without a number is an order by itself, also next
// to another without one.
func TestOrders(t *testing.T) {
	sales := []Sale{
		{ID: 1},
		{ID: 2, Order: "100200300"},
		{ID: 3},
		{ID: 4, Order: "100200300"},
		{ID: 5, Order: "100200301"},
	}

	expected := []Order{
		{Sales: []Sale{{ID: 1}}},
		{Number: "100200300", Sales: []Sale{{ID: 2, Order: "100200300"}, {ID: 4, Order: "100200300"}}},
		{Sales: []Sale{{ID: 3}}},
		{Number: "100200301", Sales: []Sale{{ID: 5, Order: "100200301"}}},
	}
	assert.Equal(t, expected, Orders(sales))
	assert.Empty(t, Orders(nil))
}

// TestOrder_Totals covers what an order comes to, which is what the broker states for it: the shares
// of all its sales, what they brought in, and the price of a share, which is the average if the order
// was filled at several.
func TestOrder_Totals(t *testing.T) {
	var order Order
	for _, n := range []string{"10", "12", "25", "3"} {
		order.Sales = append(order.Sales, Sale{Shares: shares(n), Price: shares("470.00")})
	}

	assert.Equal(t, "50", order.Shares().String())
	assert.Equal(t, "23500", order.Proceeds().String())
	assert.Equal(t, "470", order.Price().String())

	filled := Order{Sales: []Sale{
		{Shares: shares("30"), Price: shares("400")},
		{Shares: shares("10"), Price: shares("404")},
	}}
	assert.Equal(t, "401", filled.Price().String())
}

// TestOrder_GainAndTax covers the gain of an order and the tax on it, which add up those of its
// sales. Each sale is taxed on its own gain, so one at a loss takes nothing off the tax on another.
// With a sale whose cost is not known, neither is known of the order: the sum of the others would
// read as if it were all.
func TestOrder_GainAndTax(t *testing.T) {
	order := Order{Sales: []Sale{
		{Shares: shares("50"), Price: shares("410.2"), Cost: shares("162.5")},
		{Shares: shares("10"), Price: shares("410.2"), Cost: shares("420.2")},
	}}

	gain, known := order.Gain()
	require.True(t, known)
	assert.Equal(t, "12285", gain.String())

	tax, known := order.Tax(shares("26.4"))
	require.True(t, known)
	assert.Equal(t, "3269.64", tax.String())

	order.Sales = append(order.Sales, Sale{Shares: shares("1"), Price: shares("410.2")})
	_, known = order.Gain()
	assert.False(t, known)
	_, known = order.Tax(shares("26.4"))
	assert.False(t, known)
}

// TestOrder_Lots covers how many lots an order sold from, which is fewer than its sales if it was
// filled in parts that took shares of the same lot.
func TestOrder_Lots(t *testing.T) {
	assert.Equal(t, 2, Order{Sales: []Sale{{LotID: 1}, {LotID: 2}, {LotID: 1}}}.Lots())
}

// TestOrder_Cleared covers when the tax on an order is settled: once that on every sale of it is.
func TestOrder_Cleared(t *testing.T) {
	assert.True(t, Order{Sales: []Sale{{Cleared: true}, {Cleared: true}}}.Cleared())
	assert.False(t, Order{Sales: []Sale{{Cleared: true}, {}}}.Cleared())
}

// TestOrder_Validate covers what the sales of one order have in common: an order sells one stock on
// one day. The lots and the prices may differ.
func TestOrder_Validate(t *testing.T) {
	first := Sale{Date: day("2026-11-20"), Symbol: "PANW", Price: shares("470.00")}

	cases := map[string]struct {
		second Sale
		error  string
	}{
		"filled at another price": {second: Sale{Date: day("2026-11-20"), Symbol: "PANW", Price: shares("475")}},
		"another stock": {
			second: Sale{Date: day("2026-11-20"), Symbol: "AAPL"},
			error:  "order 100200300 sells PANW, not AAPL",
		},
		"another day": {
			second: Sale{Date: day("2026-12-05"), Symbol: "PANW"},
			error:  "order 100200300 is of 2026-11-20, not 2026-12-05",
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := Order{Number: "100200300", Sales: []Sale{first, c.second}}.Validate()
			if c.error == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, c.error)
		})
	}
}
