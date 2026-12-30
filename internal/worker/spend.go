package worker

import (
	"strconv"

	"github.com/coder/acp-go-sdk"
)

// Spend is what the worker says that the task has cost so far. Agents work it
// out from public API prices, also when a plan covers the use, so it is an
// estimate and not a bill.
type Spend struct {
	Amount   float64
	Currency string // or another unit, such as credits
}

func spend(c *acp.Cost) (Spend, bool) {
	if c == nil || !(c.Amount > 0) {
		return Spend{}, false
	}
	return Spend{c.Amount, oneLine(c.Currency)}, true
}

func (s Spend) String() string {
	if s.Amount <= 0 {
		return ""
	}
	if s.Currency != "USD" && s.Currency != "" {
		text := strconv.FormatFloat(s.Amount, 'f', 2, 64) + " " + s.Currency
		if len(s.Currency) != 3 { // credits are not money
			return "about " + text
		}
		return "about " + text + " at API prices"
	}
	if s.Amount < 0.01 {
		return "less than $0.01 at API prices"
	}
	return "about $" + strconv.FormatFloat(s.Amount, 'f', 2, 64) + " at API prices"
}
