package domain_test

import (
	"math"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestNetMoneyRejectsValuesOutsideIntegerRange(t *testing.T) {
	t.Parallel()

	if _, fits := domain.NetMoney(math.MinInt64, 1); fits {
		t.Fatal("underflowing net was accepted")
	}

	if net, fits := domain.NetMoney(10_000, 1000, 100, 200); !fits || net != 8700 {
		t.Fatalf("net=%d fits=%t", net, fits)
	}
}
