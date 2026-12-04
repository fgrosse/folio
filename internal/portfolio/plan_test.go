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
