package chain

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

// BuyResult 是一次 executeBuy 执行后的结果。数值全部来自交易回执里的 BuyExecuted
// 事件(链上唯一权威来源),不是模拟阶段(eth_call)的预估值——两者理论上应该一致,
// 但万一链上状态在模拟和真正广播之间发生变化(比如同一区块内被别的交易抢先成交、
// 池子被其他方向的交易影响),事件才是链上实际发生的真相,这也是合约自己"用余额差值
// 而不是nominal swap amount"这个记账原则在 Keeper 侧的延续。
type BuyResult struct {
	TxHash      common.Hash
	BlockNumber uint64
	Caller      common.Address
	AtmIn       *big.Int
	DtsOut      *big.Int
	// GasCostWei 是合约自己在 executeBuy 内部估算的近似值(gasleft()差值,详见合约注释)。
	GasCostWei *big.Int
	// ActualGasCostWei 是 Keeper 自己用交易回执 GasUsed*EffectiveGasPrice 算出的权威值,
	// 这是实现方案第五节里"权威 gas 口径以 Keeper 计算为准"的落地。
	ActualGasCostWei *big.Int
	Timestamp        *big.Int
}

// SellResult 与 BuyResult 对称。
type SellResult struct {
	TxHash           common.Hash
	BlockNumber      uint64
	Caller           common.Address
	DtsIn            *big.Int
	AtmOut           *big.Int
	GasCostWei       *big.Int
	ActualGasCostWei *big.Int
	Timestamp        *big.Int
}

// Stats 镜像合约的 MarketMakerStats。保留原始 *big.Int,不在这里做精度转换/展示格式化——
// 策略计算已经在 strategy 包完成,chain 包只负责如实搬运链上数据,展示层面的小数转换
// 交给上层(API模块)按需处理。
type Stats struct {
	TotalAtmSpentBuying      *big.Int
	TotalDtsBoughtFromBuy    *big.Int
	TotalDtsSpentSelling     *big.Int
	TotalAtmReceivedFromSell *big.Int
	BuyExecutionCount        *big.Int
	SellExecutionCount       *big.Int
	TotalGasCostWei          *big.Int
	CurrentDtsPriceInAtm     *big.Int
	CurrentAtmPriceInUsdt    *big.Int
	LastExecutionTimestamp   *big.Int
	IsPaused                 bool
	FundWallet               common.Address
}
