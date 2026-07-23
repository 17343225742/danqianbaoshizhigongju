package pricefeed

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"sync"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"
)

// 以下几段 ABI 都是手写的最小片段,只包含本模块实际会调用到的只读 view 函数。
// 没有用 abigen 生成完整绑定:链上兜底价源只需要 getReserves/token0/token1/
// liquidityPair/atmUsdtPair/decimals 这几个无参数只读方法,手写更轻量,也不用在
// 构建链路里引入 abigen 这个额外工具依赖。等 Chain/Executor 模块要签名发送
// executeBuy/executeSell 交易时,那边方法多、参数复杂,再评估是否用 abigen。
//
// 注意:ABI JSON 里的参数名不影响函数选择器(只有函数名+参数类型才影响),
// 所以这里的输出字段名不需要照抄 PancakeSwap/DTS 源码里的原始命名,
// 用干净的名字方便后面 abi.Unpack 后按位置直接类型断言。
const pairABIJSON = `[
	{"inputs":[],"name":"getReserves","outputs":[{"name":"reserve0","type":"uint112"},{"name":"reserve1","type":"uint112"},{"name":"blockTimestampLast","type":"uint32"}],"stateMutability":"view","type":"function"},
	{"inputs":[],"name":"token0","outputs":[{"name":"addr","type":"address"}],"stateMutability":"view","type":"function"},
	{"inputs":[],"name":"token1","outputs":[{"name":"addr","type":"address"}],"stateMutability":"view","type":"function"}
]`

// dtsGetterABIJSON 对应 DTS.sol 已验证源码里 liquidityPair/atmUsdtPair 两个
// public 状态变量的隐式 getter。
const dtsGetterABIJSON = `[
	{"inputs":[],"name":"liquidityPair","outputs":[{"name":"addr","type":"address"}],"stateMutability":"view","type":"function"},
	{"inputs":[],"name":"atmUsdtPair","outputs":[{"name":"addr","type":"address"}],"stateMutability":"view","type":"function"}
]`

const erc20DecimalsABIJSON = `[
	{"inputs":[],"name":"decimals","outputs":[{"name":"d","type":"uint8"}],"stateMutability":"view","type":"function"}
]`

var (
	pairABI     abi.ABI
	dtsABI      abi.ABI
	decimalsABI abi.ABI
)

func init() {
	var err error
	if pairABI, err = abi.JSON(strings.NewReader(pairABIJSON)); err != nil {
		panic(fmt.Sprintf("pricefeed: 解析 pair ABI 失败: %v", err))
	}
	if dtsABI, err = abi.JSON(strings.NewReader(dtsGetterABIJSON)); err != nil {
		panic(fmt.Sprintf("pricefeed: 解析 dts getter ABI 失败: %v", err))
	}
	if decimalsABI, err = abi.JSON(strings.NewReader(erc20DecimalsABIJSON)); err != nil {
		panic(fmt.Sprintf("pricefeed: 解析 decimals ABI 失败: %v", err))
	}
}

// onchainCaller 是本模块依赖的最小只读调用接口,与 *ethclient.Client 的
// CallContract 方法签名完全一致(结构化类型,不需要显式实现)。单独声明
// 一个只含单个方法的接口(而不是直接依赖体量更大的 bind.ContractCaller),
// 是为了单测时不需要起真实节点/fork,写一个假实现按固定字节返回数据
// 即可覆盖精度换算、双向校验等纯逻辑分支。
type onchainCaller interface {
	CallContract(ctx context.Context, call ethereum.CallMsg, blockNumber *big.Int) ([]byte, error)
}

// OnChainSource 是链上兜底价源:直接读 DTS 合约的 liquidityPair()/atmUsdtPair()
// 拿到池子地址(不硬编码,原因与 DtsAtmMarketMaker.sol 的 _dtsLiquidityPair() 一致——
// 避免链上合约、Go Keeper 两处各写各的池子地址配置,又出现类似的地址错配问题),
// 再读 getReserves() 算价格。不依赖任何外部服务,只要 RPC 可用就能取到价,
// 是 AVE.ai 主源不可用时的最后一道兜底。
type OnChainSource struct {
	caller    onchainCaller
	dtsToken  common.Address
	atmToken  common.Address
	usdtToken common.Address // 零地址代表不配置 USDT 金本位展示

	mu            sync.RWMutex
	decimalsCache map[common.Address]uint8 // decimals 不会变,查过一次就缓存,减少 RPC 调用
}

// NewOnChainSource 创建链上兜底价源。usdtToken 传零地址表示不做 USDT 金本位展示。
func NewOnChainSource(caller onchainCaller, dtsToken, atmToken, usdtToken common.Address) *OnChainSource {
	return &OnChainSource{
		caller:        caller,
		dtsToken:      dtsToken,
		atmToken:      atmToken,
		usdtToken:     usdtToken,
		decimalsCache: make(map[common.Address]uint8),
	}
}

// Name 实现 Source 接口。
func (s *OnChainSource) Name() string { return "onchain" }

// GetPrice 实现 Source 接口。
func (s *OnChainSource) GetPrice(ctx context.Context) (Price, error) {
	liquidityPair, err := callAddress(ctx, s.caller, dtsABI, s.dtsToken, "liquidityPair")
	if err != nil {
		return Price{}, fmt.Errorf("读取 DTS.liquidityPair 失败: %w", err)
	}
	dtsInAtm, err := s.quotePrice(ctx, liquidityPair, s.dtsToken, s.atmToken)
	if err != nil {
		return Price{}, fmt.Errorf("计算 DTS/ATM 价格失败: %w", err)
	}

	price := Price{DtsInAtm: dtsInAtm}

	// ATM/USDT 金本位展示价是可选的:usdtToken 未配置、DTS 合约未设置
	// atmUsdtPair、或该池子读取失败,都只影响展示字段,不能让核心的
	// DtsInAtm 价格也跟着失败——策略决策只依赖 DtsInAtm。
	if s.usdtToken != (common.Address{}) {
		if atmUsdtPair, err := callAddress(ctx, s.caller, dtsABI, s.dtsToken, "atmUsdtPair"); err == nil && atmUsdtPair != (common.Address{}) {
			if atmInUsdt, err := s.quotePrice(ctx, atmUsdtPair, s.atmToken, s.usdtToken); err == nil {
				price.AtmInUsdt = atmInUsdt
			}
		}
	}

	return price, nil
}

// quotePrice 计算 pair 池子里 base/quote 的价格(1 base = 多少 quote)。
// 与 DtsAtmMarketMaker.sol 的 _quotePrice 保持完全一致的校验逻辑:必须同时
// 确认 token0/token1 分别对应 base/quote(不管顺序),防止池子地址配置错误时
// 静默算出一个方向错误的价格。
func (s *OnChainSource) quotePrice(ctx context.Context, pair, base, quote common.Address) (decimal.Decimal, error) {
	if pair == (common.Address{}) {
		return decimal.Zero, fmt.Errorf("pair 地址为空")
	}

	token0, err := callAddress(ctx, s.caller, pairABI, pair, "token0")
	if err != nil {
		return decimal.Zero, err
	}
	token1, err := callAddress(ctx, s.caller, pairABI, pair, "token1")
	if err != nil {
		return decimal.Zero, err
	}

	var baseIsToken0 bool
	switch {
	case token0 == base && token1 == quote:
		baseIsToken0 = true
	case token0 == quote && token1 == base:
		baseIsToken0 = false
	default:
		return decimal.Zero, fmt.Errorf("pair(%s) 的 token0/token1 与预期的 base/quote 不匹配", pair.Hex())
	}

	reserve0, reserve1, err := getReserves(ctx, s.caller, pair)
	if err != nil {
		return decimal.Zero, err
	}

	var reserveBase, reserveQuote *big.Int
	if baseIsToken0 {
		reserveBase, reserveQuote = reserve0, reserve1
	} else {
		reserveBase, reserveQuote = reserve1, reserve0
	}
	if reserveBase.Sign() == 0 {
		return decimal.Zero, fmt.Errorf("pair(%s) base 储备量为0,无法计价", pair.Hex())
	}

	baseDecimals, err := s.decimalsOf(ctx, base)
	if err != nil {
		return decimal.Zero, err
	}
	quoteDecimals, err := s.decimalsOf(ctx, quote)
	if err != nil {
		return decimal.Zero, err
	}

	reserveBaseDec := decimal.NewFromBigInt(reserveBase, -int32(baseDecimals))
	reserveQuoteDec := decimal.NewFromBigInt(reserveQuote, -int32(quoteDecimals))
	return reserveQuoteDec.Div(reserveBaseDec), nil
}

func (s *OnChainSource) decimalsOf(ctx context.Context, token common.Address) (uint8, error) {
	s.mu.RLock()
	if d, ok := s.decimalsCache[token]; ok {
		s.mu.RUnlock()
		return d, nil
	}
	s.mu.RUnlock()

	data, err := decimalsABI.Pack("decimals")
	if err != nil {
		return 0, fmt.Errorf("打包 decimals 调用失败: %w", err)
	}
	raw, err := s.caller.CallContract(ctx, ethereum.CallMsg{To: &token, Data: data}, nil)
	if err != nil {
		return 0, fmt.Errorf("读取 %s 的 decimals 失败: %w", token.Hex(), err)
	}
	values, err := decimalsABI.Unpack("decimals", raw)
	if err != nil {
		return 0, fmt.Errorf("解析 %s 的 decimals 返回值失败: %w", token.Hex(), err)
	}
	if len(values) != 1 {
		return 0, fmt.Errorf("decimals 返回值数量异常: %d", len(values))
	}
	d, ok := values[0].(uint8)
	if !ok {
		return 0, fmt.Errorf("decimals 返回值类型异常")
	}

	s.mu.Lock()
	s.decimalsCache[token] = d
	s.mu.Unlock()
	return d, nil
}

// getReserves 读取 pair 的 getReserves(),独立成包级函数(不是方法)是因为
// 它只依赖 caller,不依赖 OnChainSource 的其余字段,方便单独测试。
func getReserves(ctx context.Context, caller onchainCaller, pair common.Address) (reserve0, reserve1 *big.Int, err error) {
	data, err := pairABI.Pack("getReserves")
	if err != nil {
		return nil, nil, fmt.Errorf("打包 getReserves 调用失败: %w", err)
	}
	raw, err := caller.CallContract(ctx, ethereum.CallMsg{To: &pair, Data: data}, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("调用 getReserves 失败(pair=%s): %w", pair.Hex(), err)
	}
	values, err := pairABI.Unpack("getReserves", raw)
	if err != nil {
		return nil, nil, fmt.Errorf("解析 getReserves 返回值失败(pair=%s): %w", pair.Hex(), err)
	}
	if len(values) != 3 {
		return nil, nil, fmt.Errorf("getReserves 返回值数量异常: %d", len(values))
	}
	r0, ok := values[0].(*big.Int)
	if !ok {
		return nil, nil, fmt.Errorf("getReserves reserve0 类型异常")
	}
	r1, ok := values[1].(*big.Int)
	if !ok {
		return nil, nil, fmt.Errorf("getReserves reserve1 类型异常")
	}
	return r0, r1, nil
}

// callAddress 调用一个"无参数、返回单个 address"的只读方法,pairABI/dtsABI
// 里所有的方法都是这个形状,抽成公共函数避免重复代码。
func callAddress(ctx context.Context, caller onchainCaller, contractABI abi.ABI, contract common.Address, method string) (common.Address, error) {
	data, err := contractABI.Pack(method)
	if err != nil {
		return common.Address{}, fmt.Errorf("打包 %s 调用失败: %w", method, err)
	}
	raw, err := caller.CallContract(ctx, ethereum.CallMsg{To: &contract, Data: data}, nil)
	if err != nil {
		return common.Address{}, fmt.Errorf("调用 %s 失败(合约=%s): %w", method, contract.Hex(), err)
	}
	values, err := contractABI.Unpack(method, raw)
	if err != nil {
		return common.Address{}, fmt.Errorf("解析 %s 返回值失败(合约=%s): %w", method, contract.Hex(), err)
	}
	if len(values) != 1 {
		return common.Address{}, fmt.Errorf("%s 返回值数量异常: %d", method, len(values))
	}
	addr, ok := values[0].(common.Address)
	if !ok {
		return common.Address{}, fmt.Errorf("%s 返回值类型异常", method)
	}
	return addr, nil
}
