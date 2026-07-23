package strategy

import (
	"math/big"

	"github.com/shopspring/decimal"
)

// ToTokenWei 把一个人类可读精度的十进制数量,按代币的 decimals 转换成链上整数(wei),
// 供 Chain/Executor 的 ExecuteBuy/ExecuteSell 直接使用。多余精度一律向零截断(不四舍五入)——
// Scheduler 用这个函数换算 Sizing 算出来的目标下单量/滑点保护下限,宁可少换算出一点点数量,
// 也不能因为四舍五入让实际下单量超过策略算出来的目标值。
func ToTokenWei(amount decimal.Decimal, decimals uint8) *big.Int {
	if amount.Sign() <= 0 {
		return big.NewInt(0)
	}
	return amount.Shift(int32(decimals)).BigInt()
}
