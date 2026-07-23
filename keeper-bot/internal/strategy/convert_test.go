package strategy

import (
	"math/big"
	"testing"
)

func TestToTokenWei(t *testing.T) {
	cases := []struct {
		name     string
		amount   string
		decimals uint8
		want     string
	}{
		{"18位精度整数金额", "100", 18, "100000000000000000000"},
		{"18位精度带小数", "1.5", 18, "1500000000000000000"},
		{"6位精度(USDT类代币)", "100", 6, "100000000"},
		{"精度超出decimals,多余部分截断不四舍五入", "1.1234567890123456789", 18, "1123456789012345678"},
		{"截断而不是进位:0.9999999999999999995在18位精度下截断", "1.9999999999999999995", 18, "1999999999999999999"},
		{"0decimals", "42", 0, "42"},
		{"金额为0", "0", 18, "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ToTokenWei(d(tc.amount), tc.decimals)
			want, ok := new(big.Int).SetString(tc.want, 10)
			if !ok {
				t.Fatalf("测试用例want值解析失败: %s", tc.want)
			}
			if got.Cmp(want) != 0 {
				t.Errorf("ToTokenWei(%s, %d) = %s, want %s", tc.amount, tc.decimals, got, want)
			}
		})
	}
}

func TestToTokenWei_NegativeOrZeroReturnsZero(t *testing.T) {
	// 负数金额不应该出现在正常业务流程里,但防御性地不应该产生负的wei值——
	// 直接返回0,交给调用方后续的 amount>0 校验去挡住这种异常输入。
	got := ToTokenWei(d("-5"), 18)
	if got.Sign() != 0 {
		t.Errorf("负数金额应该返回0,实际返回%s", got)
	}
}
