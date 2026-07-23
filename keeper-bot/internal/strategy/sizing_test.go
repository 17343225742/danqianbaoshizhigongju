package strategy

import "testing"

func TestComputeAmount_Adaptive(t *testing.T) {
	cfg := SizingConfig{Mode: Adaptive, MinAmount: d("100"), MaxAmount: d("1000")}
	cases := []struct {
		name           string
		deviationRatio string
		want           string
	}{
		{"偏离度0,取最小金额", "0", "100"},
		{"偏离度1,取最大金额", "1", "1000"},
		{"偏离度0.5,线性插值取中点", "0.5", "550"},
		{"偏离度0.25", "0.25", "325"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeAmount(d(tc.deviationRatio), cfg)
			if !got.Equal(d(tc.want)) {
				t.Errorf("ComputeAmount = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestComputeAmount_Fixed(t *testing.T) {
	cfg := SizingConfig{Mode: Fixed, MinAmount: d("100"), MaxAmount: d("500")}
	// Fixed 模式下无论偏离度是多少,都应该固定返回 MaxAmount,MinAmount 完全不生效。
	for _, ratio := range []string{"0", "0.3", "0.7", "1"} {
		got := ComputeAmount(d(ratio), cfg)
		if !got.Equal(d("500")) {
			t.Errorf("Fixed模式下 ComputeAmount(%s) = %s, want 500", ratio, got)
		}
	}
}

func TestComputeAmount_MinEqualsMax(t *testing.T) {
	// Min==Max 时,不管偏离度多少,结果都应该是这个固定值,不应该出现除0或异常。
	cfg := SizingConfig{Mode: Adaptive, MinAmount: d("300"), MaxAmount: d("300")}
	got := ComputeAmount(d("0.5"), cfg)
	if !got.Equal(d("300")) {
		t.Errorf("Min==Max 时 ComputeAmount = %s, want 300", got)
	}
}
