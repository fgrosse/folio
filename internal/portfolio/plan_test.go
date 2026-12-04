package portfolio

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlanSale_PartOfALot covers a target that a part of the oldest lot reaches: the plan sells the
// fewest whole shares whose proceeds, less the tax on their gain, come to the target or a little
// more. At $400 a share that cost $200 and a rate of 25%, a share nets $350, so $1,000 takes three.
func TestPlanSale_PartOfALot(t *testing.T) {
	lots := []Lot{{ID: 1, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-03-15"), Cost: shares("200")}}

	plan := PlanSale(lots, "PANW", shares("400"), shares("25"), shares("1000"))

	require.Len(t, plan.Sales, 1)
	sale := plan.Sales[0]
	assert.Equal(t, 1, sale.Lot.ID)
	assert.Equal(t, "3", sale.Shares.String())
	assert.Equal(t, "1200", sale.Proceeds.String())
	assert.Equal(t, "150", sale.Tax.String())
	assert.Equal(t, "1050", sale.Net().String())
	assert.Equal(t, "1050", plan.Net.String())
	assert.True(t, plan.Reached)
}

// TestPlanSale_SeveralLots covers a target that one lot is not enough for: the plan sells all of
// it, and the rest from the next. The first lot nets 2 × $350, and the $300 still missing take one
// share of the second, which nets $375 at its higher cost.
func TestPlanSale_SeveralLots(t *testing.T) {
	lots := []Lot{
		{ID: 1, Symbol: "PANW", Shares: shares("2"), Acquired: day("2024-03-15"), Cost: shares("200")},
		{ID: 2, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-06-15"), Cost: shares("300")},
	}

	plan := PlanSale(lots, "PANW", shares("400"), shares("25"), shares("1000"))

	require.Len(t, plan.Sales, 2)
	assert.Equal(t, 1, plan.Sales[0].Lot.ID)
	assert.Equal(t, "2", plan.Sales[0].Shares.String())
	assert.Equal(t, "700", plan.Sales[0].Net().String())
	assert.Equal(t, 2, plan.Sales[1].Lot.ID)
	assert.Equal(t, "1", plan.Sales[1].Shares.String())
	assert.Equal(t, "375", plan.Sales[1].Net().String())
	assert.Equal(t, "1075", plan.Net.String())
	assert.True(t, plan.Reached)
}

// TestPlanSale_OldestFirst covers the order the lots are sold in, which is the order they were
// acquired in, whatever the order they come in: first in, first out is how the tax office counts
// the shares of a sale in many countries.
func TestPlanSale_OldestFirst(t *testing.T) {
	lots := []Lot{
		{ID: 2, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-06-15"), Cost: shares("300")},
		{ID: 1, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-03-15"), Cost: shares("200")},
	}

	plan := PlanSale(lots, "PANW", shares("400"), shares("25"), shares("1000"))

	require.Len(t, plan.Sales, 1)
	assert.Equal(t, 1, plan.Sales[0].Lot.ID)
}

// TestPlanSale_OnlyLotsWithShares covers the lots a plan passes over: those of another stock, whose
// shares are not the ones being sold, and those that are sold already, which have none left.
func TestPlanSale_OnlyLotsWithShares(t *testing.T) {
	lots := []Lot{
		{ID: 1, Symbol: "AAPL", Shares: shares("100"), Acquired: day("2023-01-15"), Cost: shares("150")},
		{ID: 2, Symbol: "PANW", Shares: shares("10"), Sold: shares("10"), Acquired: day("2024-01-15"), Cost: shares("100")},
		{ID: 3, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-03-15"), Cost: shares("200")},
	}

	plan := PlanSale(lots, "PANW", shares("400"), shares("25"), shares("1000"))

	require.Len(t, plan.Sales, 1)
	assert.Equal(t, 3, plan.Sales[0].Lot.ID)
	assert.Equal(t, "3", plan.Sales[0].Shares.String())
}

// TestPlanSale_LotAtALoss covers a lot that is worth less than it cost: its shares are taxed nothing,
// and the loss does not make up for any tax either, so a share nets its price and $820 take three.
func TestPlanSale_LotAtALoss(t *testing.T) {
	lots := []Lot{{ID: 1, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-03-15"), Cost: shares("500")}}

	plan := PlanSale(lots, "PANW", shares("400"), shares("25"), shares("820"))

	require.Len(t, plan.Sales, 1)
	assert.Equal(t, "3", plan.Sales[0].Shares.String())
	assert.Equal(t, "0", plan.Sales[0].Tax.String())
	assert.Equal(t, "1200", plan.Net.String())
	assert.True(t, plan.Reached)
}

// TestPlanSale_UnknownCost covers a lot whose cost is not known, which a plan taxes as if all its
// shares sell for were gain: that is the most they can be taxed, so the plan does not come up short.
// At a rate of 100% such a share nets nothing, and the plan sells all the lot has without getting
// anywhere, rather than work out how many of them it takes.
func TestPlanSale_UnknownCost(t *testing.T) {
	lots := []Lot{
		{ID: 1, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-03-15")},
		{ID: 2, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-06-15"), Cost: shares("200")},
	}

	plan := PlanSale(lots, "PANW", shares("400"), shares("25"), shares("1000"))
	require.Len(t, plan.Sales, 1)
	assert.Equal(t, "4", plan.Sales[0].Shares.String())
	assert.Equal(t, "400", plan.Sales[0].Tax.String())

	plan = PlanSale(lots, "PANW", shares("400"), shares("100"), shares("1000"))
	require.Len(t, plan.Sales, 2)
	assert.Equal(t, "100", plan.Sales[0].Shares.String())
	assert.Equal(t, "0", plan.Sales[0].Net().String())
	assert.Equal(t, "5", plan.Sales[1].Shares.String())
}

// TestPlanSale_CentBoundary covers a target that one share reaches only once its tax is rounded to
// the cent: at $400 a share that cost $199.99 and a rate of 26.4%, the tax is $52.80264, which is
// $52.80 to the cent, and one share nets the $347.20 the target asks for. Before the rounding it
// nets a fraction of a cent less, which is no reason to sell a second share.
func TestPlanSale_CentBoundary(t *testing.T) {
	lots := []Lot{{ID: 1, Symbol: "PANW", Shares: shares("100"), Acquired: day("2024-03-15"), Cost: shares("199.99")}}

	plan := PlanSale(lots, "PANW", shares("400"), shares("26.4"), shares("347.20"))

	require.Len(t, plan.Sales, 1)
	assert.Equal(t, "1", plan.Sales[0].Shares.String())
	assert.Equal(t, "347.2", plan.Net.String())
	assert.True(t, plan.Reached)
}

// TestPlanSale_WholeOrder covers lots of a fraction of a share, which an employer's plan releases:
// the whole shares are those of the order, not of every lot, and the broker takes them from the
// lots oldest first. 3 shares reach $300, which are the 2.5 of the first lot and half of one of the
// second.
func TestPlanSale_WholeOrder(t *testing.T) {
	lots := []Lot{
		{ID: 1, Symbol: "PANW", Shares: shares("2.5"), Acquired: day("2024-03-15"), Cost: shares("100")},
		{ID: 2, Symbol: "PANW", Shares: shares("10"), Acquired: day("2024-06-15"), Cost: shares("100")},
	}

	plan := PlanSale(lots, "PANW", shares("100"), shares("0"), shares("300"))

	require.Len(t, plan.Sales, 2)
	assert.Equal(t, "2.5", plan.Sales[0].Shares.String())
	assert.Equal(t, "0.5", plan.Sales[1].Shares.String())
	assert.Equal(t, "300", plan.Net.String())
}

func TestPlanSale_WholeOrderPastTheTarget(t *testing.T) {
	lots := []Lot{
		{ID: 1, Symbol: "PANW", Shares: shares("2.5"), Acquired: day("2024-03-15"), Cost: shares("100")},
		{ID: 2, Symbol: "PANW", Shares: shares("10"), Acquired: day("2024-06-15"), Cost: shares("100")},
	}

	plan := PlanSale(lots, "PANW", shares("100"), shares("0"), shares("225"))

	require.Len(t, plan.Sales, 2)
	assert.Equal(t, "2.5", plan.Sales[0].Shares.String())
	assert.Equal(t, "0.5", plan.Sales[1].Shares.String())
	assert.Equal(t, "300", plan.Net.String())
	assert.True(t, plan.Reached)
}

func TestPlanSale_ProceedsOfTheWholeOrder(t *testing.T) {
	// Each half share sells for $50.035, which is $50.04 to the cent, but the order of one share
	// brings in $100.07, a cent short of the target.
	lots := []Lot{
		{ID: 1, Symbol: "PANW", Shares: shares("0.5"), Acquired: day("2024-03-15"), Cost: shares("100")},
		{ID: 2, Symbol: "PANW", Shares: shares("0.5"), Acquired: day("2024-06-15"), Cost: shares("100")},
		{ID: 3, Symbol: "PANW", Shares: shares("10"), Acquired: day("2024-09-15"), Cost: shares("100")},
	}

	plan := PlanSale(lots, "PANW", shares("100.07"), shares("0"), shares("100.08"))

	require.Len(t, plan.Sales, 3)
	assert.Equal(t, "1", plan.Sales[2].Shares.String())
	assert.Equal(t, "200.14", plan.Net.String())
	assert.True(t, plan.Reached)
}
