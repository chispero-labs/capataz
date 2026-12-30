package worker

import (
	"testing"

	"github.com/coder/acp-go-sdk"
)

func TestSpend(t *testing.T) {
	for _, tt := range []struct {
		cost *acp.Cost
		want string
	}{
		{nil, ""},
		{&acp.Cost{Currency: "USD"}, ""},
		{&acp.Cost{Amount: -1, Currency: "USD"}, ""},
		{&acp.Cost{Amount: 0.004, Currency: "USD"}, "less than $0.01 at API prices"},
		{&acp.Cost{Amount: 1.239, Currency: "USD"}, "about $1.24 at API prices"},
		{&acp.Cost{Amount: 2, Currency: "EUR"}, "about 2.00 EUR at API prices"},
		{&acp.Cost{Amount: 2.5, Currency: "cre\x1bdits\n"}, "about 2.50 credits"},
	} {
		s, ok := spend(tt.cost)
		if got := s.String(); got != tt.want || ok != (got != "") {
			t.Errorf("%+v = %q, %v, want %q", tt.cost, got, ok, tt.want)
		}
	}
}
