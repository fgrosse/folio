package portfolio

import (
	"strings"

	"github.com/shopspring/decimal"
)

// FormatUSD renders an amount of money in dollars, to the cent and with the thousands set apart by
// commas, such as "$12,345.60".
func FormatUSD(amount decimal.Decimal) string {
	return formatMoney(amount, "$")
}

// FormatEUR renders an amount of money in euros the way FormatUSD does in dollars, such as
// "€12,345.60", so that the two read alike next to each other.
func FormatEUR(amount decimal.Decimal) string {
	return formatMoney(amount, "€")
}

// formatMoney renders amount after the sign of its currency, to the cent and with the thousands set
// apart by commas.
func formatMoney(amount decimal.Decimal, currency string) string {
	sign := ""
	if amount.IsNegative() {
		sign = "-"
	}

	units, cents, _ := strings.Cut(amount.Abs().StringFixed(2), ".")

	// The commas go in from the right, before every group of three digits but the first.
	var grouped strings.Builder
	for i, digit := range units {
		if i > 0 && (len(units)-i)%3 == 0 {
			grouped.WriteRune(',')
		}
		grouped.WriteRune(digit)
	}

	return sign + currency + grouped.String() + "." + cents
}
