package pricefeed

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"testing"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"
)

// fakeCaller 用预先打包好的 ABI 输出字节模拟链上只读调用,不需要真实节点/fork
// 就能覆盖精度换算、双向校验等纯逻辑分支。key 用"合约地址+4字节选择器",
// 因为本模块用到的方法都没有参数,选择器足以唯一定位一次调用。
type fakeCaller struct {
	t         *testing.T
	responses map[string][]byte
	errs      map[string]error
	calls     map[string]int // 记录每个 key 被调用次数,用于验证 decimals 缓存生效
}

func newFakeCaller(t *testing.T) *fakeCaller {
	t.Helper()
	return &fakeCaller{
		t:         t,
		responses: map[string][]byte{},
		errs:      map[string]error{},
		calls:     map[string]int{},
	}
}

func fakeKey(contract common.Address, data []byte) string {
	return contract.Hex() + "|" + fmt.Sprintf("%x", data[:4])
}

func (f *fakeCaller) CallContract(_ context.Context, call ethereum.CallMsg, _ *big.Int) ([]byte, error) {
	k := fakeKey(*call.To, call.Data)
	f.calls[k]++
	if err, ok := f.errs[k]; ok {
		return nil, err
	}
	if resp, ok := f.responses[k]; ok {
		return resp, nil
	}
	return nil, fmt.Errorf("fakeCaller: 未配置响应 contract=%s selector=%x", call.To.Hex(), call.Data[:4])
}

func (f *fakeCaller) setAddress(contract common.Address, contractABI abi.ABI, method string, result common.Address) {
	data, err := contractABI.Pack(method)
	if err != nil {
		f.t.Fatalf("打包%s失败: %v", method, err)
	}
	packed, err := contractABI.Methods[method].Outputs.Pack(result)
	if err != nil {
		f.t.Fatalf("打包%s返回值失败: %v", method, err)
	}
	f.responses[fakeKey(contract, data)] = packed
}

func (f *fakeCaller) setReserves(contract common.Address, r0, r1 *big.Int, ts uint32) {
	data, err := pairABI.Pack("getReserves")
	if err != nil {
		f.t.Fatalf("打包getReserves失败: %v", err)
	}
	packed, err := pairABI.Methods["getReserves"].Outputs.Pack(r0, r1, ts)
	if err != nil {
		f.t.Fatalf("打包getReserves返回值失败: %v", err)
	}
	f.responses[fakeKey(contract, data)] = packed
}

func (f *fakeCaller) setDecimals(contract common.Address, d uint8) {
	data, err := decimalsABI.Pack("decimals")
	if err != nil {
		f.t.Fatalf("打包decimals失败: %v", err)
	}
	packed, err := decimalsABI.Methods["decimals"].Outputs.Pack(d)
	if err != nil {
		f.t.Fatalf("打包decimals返回值失败: %v", err)
	}
	f.responses[fakeKey(contract, data)] = packed
}

// setRaw 直接注入一段任意字节作为响应,用于模拟"RPC 节点返回的数据跟 ABI
// 编码规则对不上"这种异常场景(malformed 响应),不能通过 Outputs.Pack 构造
// (Pack 出来的字节永远是自洽的),必须手写字节绕开正常编码路径。
func (f *fakeCaller) setRaw(contract common.Address, contractABI abi.ABI, method string, raw []byte) {
	data, err := contractABI.Pack(method)
	if err != nil {
		f.t.Fatalf("打包%s失败: %v", method, err)
	}
	f.responses[fakeKey(contract, data)] = raw
}

func (f *fakeCaller) setError(contract common.Address, contractABI abi.ABI, method string, err error) {
	data, packErr := contractABI.Pack(method)
	if packErr != nil {
		f.t.Fatalf("打包%s失败: %v", method, packErr)
	}
	f.errs[fakeKey(contract, data)] = err
}

func addr(s string) common.Address { return common.HexToAddress(s) }

// 测试用的固定地址,含义与真实项目一致但不是真实地址,避免和真实链上地址混淆。
var (
	testDts       = addr("0x1000000000000000000000000000000000000dd")
	testAtm       = addr("0x2000000000000000000000000000000000000aa")
	testUsdt      = addr("0x3000000000000000000000000000000000000uu")
	testDtsPair   = addr("0x4000000000000000000000000000000000000p1")
	testUsdtPair  = addr("0x5000000000000000000000000000000000000p2")
	testWrongPair = addr("0x6000000000000000000000000000000000000wp")
)

// setupHappyPath 配置一套"DTS/ATM 池 + ATM/USDT 池都正常"的完整场景:
// DTS decimals=18, ATM decimals=18, USDT decimals=18,
// DTS/ATM 池 reserve: 1,000,000 DTS / 500,000 ATM => 1 DTS = 0.5 ATM
// ATM/USDT 池 reserve: 500,000 ATM / 250,000 USDT => 1 ATM = 0.5 USDT
func setupHappyPath(t *testing.T) *fakeCaller {
	t.Helper()
	fc := newFakeCaller(t)

	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDts, dtsABI, "atmUsdtPair", testUsdtPair)

	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
	fc.setReserves(testDtsPair, big.NewInt(0).Mul(big.NewInt(1_000_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), 0)

	fc.setAddress(testUsdtPair, pairABI, "token0", testAtm)
	fc.setAddress(testUsdtPair, pairABI, "token1", testUsdt)
	fc.setReserves(testUsdtPair, big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(250_000), big.NewInt(1e18)), 0)

	fc.setDecimals(testDts, 18)
	fc.setDecimals(testAtm, 18)
	fc.setDecimals(testUsdt, 18)

	return fc
}

func TestOnChainSource_GetPrice_HappyPath(t *testing.T) {
	fc := setupHappyPath(t)
	src := NewOnChainSource(fc, testDts, testAtm, testUsdt)

	price, err := src.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("GetPrice 失败: %v", err)
	}
	if !price.DtsInAtm.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("DtsInAtm = %s, want 0.5", price.DtsInAtm)
	}
	if !price.AtmInUsdt.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("AtmInUsdt = %s, want 0.5", price.AtmInUsdt)
	}
	if src.Name() != "onchain" {
		t.Errorf("Name() = %s, want onchain", src.Name())
	}
}

func TestOnChainSource_GetPrice_TokenOrderReversed(t *testing.T) {
	// token0/token1 顺序颠倒(池子里 DTS 是 token1、ATM 是 token0)也应该算出同样的价格,
	// 因为池子的 token0/token1 顺序本来就是按地址大小排的,不代表任何业务含义。
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDts, dtsABI, "atmUsdtPair", common.Address{}) // 不配置usdt池

	fc.setAddress(testDtsPair, pairABI, "token0", testAtm)
	fc.setAddress(testDtsPair, pairABI, "token1", testDts)
	// reserve0对应token0(ATM)=500,000, reserve1对应token1(DTS)=1,000,000
	fc.setReserves(testDtsPair, big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(1_000_000), big.NewInt(1e18)), 0)
	fc.setDecimals(testDts, 18)
	fc.setDecimals(testAtm, 18)

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{}) // usdtToken 不配置
	price, err := src.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("GetPrice 失败: %v", err)
	}
	if !price.DtsInAtm.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("DtsInAtm = %s, want 0.5", price.DtsInAtm)
	}
	if !price.AtmInUsdt.IsZero() {
		t.Errorf("未配置usdtToken时 AtmInUsdt 应为零值, got %s", price.AtmInUsdt)
	}
}

func TestOnChainSource_GetPrice_DifferentDecimals(t *testing.T) {
	// USDT 在 BSC 上是18位精度,但用不同精度(比如6位,模拟以太坊USDT那种场景)
	// 验证精度换算没有硬编码18。
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDts, dtsABI, "atmUsdtPair", testUsdtPair)

	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
	fc.setReserves(testDtsPair, big.NewInt(0).Mul(big.NewInt(1_000_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), 0)

	fc.setAddress(testUsdtPair, pairABI, "token0", testAtm)
	fc.setAddress(testUsdtPair, pairABI, "token1", testUsdt)
	// ATM(18位) reserve=500,000; USDT(6位) reserve=250,000 => 1 ATM = 0.5 USDT
	fc.setReserves(testUsdtPair, big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), big.NewInt(250_000_000_000), 0) // 250,000 * 1e6

	fc.setDecimals(testDts, 18)
	fc.setDecimals(testAtm, 18)
	fc.setDecimals(testUsdt, 6)

	src := NewOnChainSource(fc, testDts, testAtm, testUsdt)
	price, err := src.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("GetPrice 失败: %v", err)
	}
	if !price.AtmInUsdt.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("AtmInUsdt = %s, want 0.5 (精度换算错误)", price.AtmInUsdt)
	}
}

func TestOnChainSource_GetPrice_LiquidityPairReadFails(t *testing.T) {
	fc := newFakeCaller(t)
	fc.setError(testDts, dtsABI, "liquidityPair", errors.New("rpc超时"))
	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})

	_, err := src.GetPrice(context.Background())
	if err == nil {
		t.Fatal("期望返回错误,实际为nil")
	}
}

func TestOnChainSource_QuotePrice_TokenMismatch(t *testing.T) {
	// pair 的 token0/token1 都跟预期的 base/quote 对不上(配置错误的场景),
	// 必须报错,不能静默算出一个方向错误的价格。
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testWrongPair)
	fc.setAddress(testWrongPair, pairABI, "token0", testAtm)
	fc.setAddress(testWrongPair, pairABI, "token1", testUsdt) // 既不是DTS也没配对上

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	_, err := src.GetPrice(context.Background())
	if err == nil {
		t.Fatal("token0/token1 与预期不匹配时应该报错,实际未报错")
	}
}

func TestOnChainSource_QuotePrice_ZeroReserve(t *testing.T) {
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
	fc.setReserves(testDtsPair, big.NewInt(0), big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), 0)

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	_, err := src.GetPrice(context.Background())
	if err == nil {
		t.Fatal("base储备量为0时应该报错,实际未报错")
	}
}

func TestOnChainSource_QuotePrice_ZeroPairAddress(t *testing.T) {
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", common.Address{})

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	_, err := src.GetPrice(context.Background())
	if err == nil {
		t.Fatal("liquidityPair为零地址时应该报错,实际未报错")
	}
}

func TestOnChainSource_GetPrice_UsdtPairMissingIsNonFatal(t *testing.T) {
	// DTS 合约里 atmUsdtPair 是零地址(未配置)时,核心的 DtsInAtm 价格仍应正常返回,
	// 只是 AtmInUsdt 保持零值,不能让整个 GetPrice 失败。
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDts, dtsABI, "atmUsdtPair", common.Address{})
	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
	fc.setReserves(testDtsPair, big.NewInt(0).Mul(big.NewInt(1_000_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), 0)
	fc.setDecimals(testDts, 18)
	fc.setDecimals(testAtm, 18)

	src := NewOnChainSource(fc, testDts, testAtm, testUsdt) // usdtToken已配置,但DTS侧没配对应池子
	price, err := src.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("atmUsdtPair缺失不应导致GetPrice整体失败: %v", err)
	}
	if !price.DtsInAtm.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("DtsInAtm = %s, want 0.5", price.DtsInAtm)
	}
	if !price.AtmInUsdt.IsZero() {
		t.Errorf("atmUsdtPair缺失时 AtmInUsdt 应为零值, got %s", price.AtmInUsdt)
	}
}

func TestOnChainSource_GetPrice_UsdtQuoteFailureIsNonFatal(t *testing.T) {
	// atmUsdtPair 配置了、也读到地址了,但这个池子本身读取失败(比如token不匹配),
	// 同样不应该影响核心的 DtsInAtm。
	fc := setupHappyPath(t)
	// 覆盖掉 usdt 池的 token0,让它跟预期对不上,制造读取失败
	fc.setAddress(testUsdtPair, pairABI, "token0", testUsdt)
	fc.setAddress(testUsdtPair, pairABI, "token1", testDts) // 跟ATM/USDT都对不上

	src := NewOnChainSource(fc, testDts, testAtm, testUsdt)
	price, err := src.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("USDT池读取失败不应导致GetPrice整体失败: %v", err)
	}
	if !price.DtsInAtm.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("DtsInAtm = %s, want 0.5", price.DtsInAtm)
	}
	if !price.AtmInUsdt.IsZero() {
		t.Errorf("USDT池读取失败时 AtmInUsdt 应保持零值, got %s", price.AtmInUsdt)
	}
}

func TestOnChainSource_DecimalsCache(t *testing.T) {
	fc := setupHappyPath(t)
	src := NewOnChainSource(fc, testDts, testAtm, testUsdt)

	if _, err := src.GetPrice(context.Background()); err != nil {
		t.Fatalf("第一次 GetPrice 失败: %v", err)
	}
	if _, err := src.GetPrice(context.Background()); err != nil {
		t.Fatalf("第二次 GetPrice 失败: %v", err)
	}

	data, _ := decimalsABI.Pack("decimals")
	dtsDecimalsKey := fakeKey(testDts, data)
	if got := fc.calls[dtsDecimalsKey]; got != 1 {
		t.Errorf("decimals 应该被缓存,只调用1次,实际调用%d次", got)
	}
}

func TestOnChainSource_QuotePrice_Token0ReadFails(t *testing.T) {
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setError(testDtsPair, pairABI, "token0", errors.New("rpc超时"))

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	if _, err := src.GetPrice(context.Background()); err == nil {
		t.Fatal("token0读取失败时应该报错,实际未报错")
	}
}

func TestOnChainSource_QuotePrice_Token1ReadFails(t *testing.T) {
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setError(testDtsPair, pairABI, "token1", errors.New("rpc超时"))

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	if _, err := src.GetPrice(context.Background()); err == nil {
		t.Fatal("token1读取失败时应该报错,实际未报错")
	}
}

func TestOnChainSource_QuotePrice_GetReservesFails(t *testing.T) {
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
	fc.setError(testDtsPair, pairABI, "getReserves", errors.New("rpc超时"))

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	if _, err := src.GetPrice(context.Background()); err == nil {
		t.Fatal("getReserves读取失败时应该报错,实际未报错")
	}
}

func TestOnChainSource_QuotePrice_QuoteDecimalsReadFails(t *testing.T) {
	// base(DTS)的decimals能正常读到,quote(ATM)的decimals读取失败——
	// 验证 quotePrice 里第二次 decimalsOf 调用的错误分支也会被正确传播。
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
	fc.setReserves(testDtsPair, big.NewInt(0).Mul(big.NewInt(1_000_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), 0)
	fc.setDecimals(testDts, 18)
	fc.setError(testAtm, decimalsABI, "decimals", errors.New("rpc超时"))

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	if _, err := src.GetPrice(context.Background()); err == nil {
		t.Fatal("quote侧decimals读取失败时应该报错,实际未报错")
	}
}

func TestOnChainSource_MalformedResponse(t *testing.T) {
	// 模拟节点返回一段跟 ABI 编码规则完全对不上的垃圾数据(比如网络问题导致
	// 响应被截断/篡改),三个调用路径(callAddress/getReserves/decimalsOf)
	// 都应该干净地返回错误,而不是 panic。
	garbage := []byte{0x01, 0x02, 0x03}

	t.Run("callAddress", func(t *testing.T) {
		fc := newFakeCaller(t)
		fc.setRaw(testDts, dtsABI, "liquidityPair", garbage)
		src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
		if _, err := src.GetPrice(context.Background()); err == nil {
			t.Fatal("liquidityPair返回垃圾数据时应该报错,实际未报错")
		}
	})

	t.Run("getReserves", func(t *testing.T) {
		fc := newFakeCaller(t)
		fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
		fc.setAddress(testDtsPair, pairABI, "token0", testDts)
		fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
		fc.setRaw(testDtsPair, pairABI, "getReserves", garbage)
		src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
		if _, err := src.GetPrice(context.Background()); err == nil {
			t.Fatal("getReserves返回垃圾数据时应该报错,实际未报错")
		}
	})

	t.Run("decimalsOf", func(t *testing.T) {
		fc := newFakeCaller(t)
		fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
		fc.setAddress(testDtsPair, pairABI, "token0", testDts)
		fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
		fc.setReserves(testDtsPair, big.NewInt(0).Mul(big.NewInt(1_000_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), 0)
		fc.setRaw(testDts, decimalsABI, "decimals", garbage)
		src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
		if _, err := src.GetPrice(context.Background()); err == nil {
			t.Fatal("decimals返回垃圾数据时应该报错,实际未报错")
		}
	})
}

func TestOnChainSource_DecimalsReadFails(t *testing.T) {
	fc := newFakeCaller(t)
	fc.setAddress(testDts, dtsABI, "liquidityPair", testDtsPair)
	fc.setAddress(testDtsPair, pairABI, "token0", testDts)
	fc.setAddress(testDtsPair, pairABI, "token1", testAtm)
	fc.setReserves(testDtsPair, big.NewInt(0).Mul(big.NewInt(1_000_000), big.NewInt(1e18)), big.NewInt(0).Mul(big.NewInt(500_000), big.NewInt(1e18)), 0)
	fc.setError(testDts, decimalsABI, "decimals", errors.New("rpc超时"))

	src := NewOnChainSource(fc, testDts, testAtm, common.Address{})
	_, err := src.GetPrice(context.Background())
	if err == nil {
		t.Fatal("decimals读取失败时应该报错,实际未报错")
	}
}
