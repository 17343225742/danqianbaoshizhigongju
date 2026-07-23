package strategy

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal {
	v, err := decimal.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return v
}

func TestComputeBand(t *testing.T) {
	cases := []struct {
		name               string
		baseline           string
		upPct, downPct     string
		wantUpper, wantLow string
	}{
		{"对称5%", "100", "0.05", "0.05", "105", "95"},
		{"不对称涨跌", "100", "0.10", "0.02", "110", "98"},
		{"精度到0.01%", "100", "0.0001", "0.0001", "100.01", "99.99"},
		{"涨跌幅为0(区间退化为一个点)", "100", "0", "0", "100", "100"},
		{"基准价带小数", "0.00012345", "0.05", "0.05", "0.0001296225", "0.0001172775"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			band := ComputeBand(d(tc.baseline), d(tc.upPct), d(tc.downPct))
			if !band.Upper.Equal(d(tc.wantUpper)) {
				t.Errorf("Upper = %s, want %s", band.Upper, tc.wantUpper)
			}
			if !band.Lower.Equal(d(tc.wantLow)) {
				t.Errorf("Lower = %s, want %s", band.Lower, tc.wantLow)
			}
		})
	}
}
