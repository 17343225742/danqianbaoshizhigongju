package chain

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

// newTestExecutor 生成一把随机测试私钥(不是任何真实账户,用 crypto/rand 现生成),
// 用来验证 NewExecutor 的私钥解析/地址派生逻辑,并返回配套的 fakeBackend 供编排调用行为。
func newTestExecutor(t *testing.T) (*Executor, *fakeBackend, common.Address) {
	t.Helper()
	backend := newFakeBackend(t)
	contractAddr := common.HexToAddress("0x9000000000000000000000000000000000000cc")

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	privHex := common.Bytes2Hex(crypto.FromECDSA(key))

	exec, err := NewExecutor(backend, contractAddr, privHex, big.NewInt(56))
	if err != nil {
		t.Fatalf("NewExecutor失败: %v", err)
	}
	return exec, backend, contractAddr
}

func TestNewExecutor_KeeperAddressDerivedCorrectly(t *testing.T) {
	backend := newFakeBackend(t)
	contractAddr := common.HexToAddress("0x9000000000000000000000000000000000000cc")

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	wantAddr := crypto.PubkeyToAddress(key.PublicKey)
	privHex := common.Bytes2Hex(crypto.FromECDSA(key))

	// 带0x前缀和不带前缀都应该正常解析。
	for _, hex := range []string{privHex, "0x" + privHex} {
		exec, err := NewExecutor(backend, contractAddr, hex, big.NewInt(56))
		if err != nil {
			t.Fatalf("NewExecutor失败(hex=%s): %v", hex, err)
		}
		if exec.KeeperAddress() != wantAddr {
			t.Errorf("KeeperAddress() = %s, want %s", exec.KeeperAddress().Hex(), wantAddr.Hex())
		}
	}
}

func TestNewExecutor_InvalidPrivateKey(t *testing.T) {
	backend := newFakeBackend(t)
	contractAddr := common.HexToAddress("0x9000000000000000000000000000000000000cc")

	_, err := NewExecutor(backend, contractAddr, "not-a-hex-key", big.NewInt(56))
	if err == nil {
		t.Fatal("非法私钥应该报错,实际未报错")
	}
}

// buildEventLog 构造一条符合 ABI 编码的事件日志,indexed 字段(caller)编码进 Topics,
// 非indexed字段编码进 Data——跟真实链上日志的编码方式完全一致。
func buildEventLog(t *testing.T, eventName string, contract, caller common.Address, nonIndexed ...any) *types.Log {
	t.Helper()
	ev := MarketMakerABI.Events[eventName]
	data, err := ev.Inputs.NonIndexed().Pack(nonIndexed...)
	if err != nil {
		t.Fatalf("打包%s非索引字段失败: %v", eventName, err)
	}
	return &types.Log{
		Address: contract,
		Topics:  []common.Hash{ev.ID, common.BytesToHash(caller.Bytes())},
		Data:    data,
	}
}

func packExecuteBuyReturn(t *testing.T, dtsOut *big.Int) []byte {
	t.Helper()
	packed, err := MarketMakerABI.Methods["executeBuy"].Outputs.Pack(dtsOut)
	if err != nil {
		t.Fatalf("打包executeBuy返回值失败: %v", err)
	}
	return packed
}

func packExecuteSellReturn(t *testing.T, atmOut *big.Int) []byte {
	t.Helper()
	packed, err := MarketMakerABI.Methods["executeSell"].Outputs.Pack(atmOut)
	if err != nil {
		t.Fatalf("打包executeSell返回值失败: %v", err)
	}
	return packed
}

func TestExecutor_ExecuteBuy_HappyPath(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	keeperAddr := exec.KeeperAddress()

	atmIn := big.NewInt(1000)
	minDtsOut := big.NewInt(1)
	simulatedDtsOut := big.NewInt(999)  // 模拟阶段的预估值——故意跟事件里的不一样
	actualDtsOut := big.NewInt(1234)    // 事件(权威来源)里的真实成交值

	callData, err := MarketMakerABI.Pack("executeBuy", atmIn, minDtsOut)
	if err != nil {
		t.Fatalf("打包executeBuy调用失败: %v", err)
	}
	backend.setCallResponse(contractAddr, callData, packExecuteBuyReturn(t, simulatedDtsOut))

	gasCostWei := big.NewInt(50_000_000_000_000)
	timestamp := big.NewInt(1700000000)
	logEntry := buildEventLog(t, "BuyExecuted", contractAddr, keeperAddr, atmIn, actualDtsOut, gasCostWei, timestamp)
	backend.nextReceiptLogs = []*types.Log{logEntry}

	result, err := exec.ExecuteBuy(context.Background(), atmIn, minDtsOut)
	if err != nil {
		t.Fatalf("ExecuteBuy失败: %v", err)
	}

	if result.DtsOut.Cmp(actualDtsOut) != 0 {
		t.Errorf("DtsOut = %s, want %s (应该以事件为准,不是模拟阶段的预估值 %s)", result.DtsOut, actualDtsOut, simulatedDtsOut)
	}
	if result.AtmIn.Cmp(atmIn) != 0 {
		t.Errorf("AtmIn = %s, want %s", result.AtmIn, atmIn)
	}
	if result.Caller != keeperAddr {
		t.Errorf("Caller = %s, want %s", result.Caller.Hex(), keeperAddr.Hex())
	}
	if result.GasCostWei.Cmp(gasCostWei) != 0 {
		t.Errorf("GasCostWei = %s, want %s", result.GasCostWei, gasCostWei)
	}
	wantActualGas := new(big.Int).Mul(big.NewInt(int64(backend.nextReceiptGasUsed)), backend.nextReceiptGasPrice)
	if result.ActualGasCostWei.Cmp(wantActualGas) != 0 {
		t.Errorf("ActualGasCostWei = %s, want %s (GasUsed*EffectiveGasPrice)", result.ActualGasCostWei, wantActualGas)
	}
	if result.BlockNumber != backend.nextReceiptBlockNumber {
		t.Errorf("BlockNumber = %d, want %d", result.BlockNumber, backend.nextReceiptBlockNumber)
	}
	if len(backend.sentTxs) != 1 {
		t.Fatalf("应该恰好发送1笔交易,实际发送%d笔", len(backend.sentTxs))
	}
}

func TestExecutor_ExecuteBuy_SimulateFailsBlocksRealSend(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	atmIn := big.NewInt(1000)
	minDtsOut := big.NewInt(1)

	callData, _ := MarketMakerABI.Pack("executeBuy", atmIn, minDtsOut)
	backend.setCallError(contractAddr, callData, errors.New("execution reverted: MM: not keeper"))

	_, err := exec.ExecuteBuy(context.Background(), atmIn, minDtsOut)
	if err == nil {
		t.Fatal("模拟失败时ExecuteBuy应该报错,实际未报错")
	}
	if len(backend.sentTxs) != 0 {
		t.Errorf("模拟失败不应该广播真实交易,实际发送了%d笔", len(backend.sentTxs))
	}
}

func TestExecutor_ExecuteBuy_TransactionReverted(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	atmIn := big.NewInt(1000)
	minDtsOut := big.NewInt(1)

	callData, _ := MarketMakerABI.Pack("executeBuy", atmIn, minDtsOut)
	backend.setCallResponse(contractAddr, callData, packExecuteBuyReturn(t, big.NewInt(999)))
	backend.nextReceiptStatus = types.ReceiptStatusFailed // 模拟通过但真实广播后revert(链上状态变化)

	_, err := exec.ExecuteBuy(context.Background(), atmIn, minDtsOut)
	if err == nil {
		t.Fatal("回执状态失败时ExecuteBuy应该报错,实际未报错")
	}
}

func TestExecutor_ExecuteBuy_EventMissingFromReceipt(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	atmIn := big.NewInt(1000)
	minDtsOut := big.NewInt(1)

	callData, _ := MarketMakerABI.Pack("executeBuy", atmIn, minDtsOut)
	backend.setCallResponse(contractAddr, callData, packExecuteBuyReturn(t, big.NewInt(999)))
	backend.nextReceiptLogs = nil // 交易成功但回执里没有 BuyExecuted 日志(异常场景)

	_, err := exec.ExecuteBuy(context.Background(), atmIn, minDtsOut)
	if err == nil {
		t.Fatal("回执里找不到BuyExecuted事件时应该报错,实际未报错")
	}
}

func TestExecutor_ExecuteBuy_SendTransactionFails(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	atmIn := big.NewInt(1000)
	minDtsOut := big.NewInt(1)

	callData, _ := MarketMakerABI.Pack("executeBuy", atmIn, minDtsOut)
	backend.setCallResponse(contractAddr, callData, packExecuteBuyReturn(t, big.NewInt(999)))
	backend.sendErr = errors.New("rpc: connection refused")

	_, err := exec.ExecuteBuy(context.Background(), atmIn, minDtsOut)
	if err == nil {
		t.Fatal("SendTransaction失败时ExecuteBuy应该报错,实际未报错")
	}
}

func TestExecutor_ExecuteSell_HappyPath(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	keeperAddr := exec.KeeperAddress()

	dtsIn := big.NewInt(2000)
	minAtmOut := big.NewInt(1)
	actualAtmOut := big.NewInt(555)

	callData, _ := MarketMakerABI.Pack("executeSell", dtsIn, minAtmOut)
	backend.setCallResponse(contractAddr, callData, packExecuteSellReturn(t, big.NewInt(400)))

	gasCostWei := big.NewInt(40_000_000_000_000)
	timestamp := big.NewInt(1700000001)
	logEntry := buildEventLog(t, "SellExecuted", contractAddr, keeperAddr, dtsIn, actualAtmOut, gasCostWei, timestamp)
	backend.nextReceiptLogs = []*types.Log{logEntry}

	result, err := exec.ExecuteSell(context.Background(), dtsIn, minAtmOut)
	if err != nil {
		t.Fatalf("ExecuteSell失败: %v", err)
	}
	if result.AtmOut.Cmp(actualAtmOut) != 0 {
		t.Errorf("AtmOut = %s, want %s", result.AtmOut, actualAtmOut)
	}
	if result.DtsIn.Cmp(dtsIn) != 0 {
		t.Errorf("DtsIn = %s, want %s", result.DtsIn, dtsIn)
	}
	if result.Caller != keeperAddr {
		t.Errorf("Caller = %s, want %s", result.Caller.Hex(), keeperAddr.Hex())
	}
}

func TestExecutor_ExecuteBuyAndSell_MutexSerializes(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	keeperAddr := exec.KeeperAddress()
	backend.sendDelay = true // 故意制造窗口期,给并发争用一个被观察到的机会

	atmIn, minDtsOut := big.NewInt(1000), big.NewInt(1)
	dtsIn, minAtmOut := big.NewInt(2000), big.NewInt(1)

	buyCallData, _ := MarketMakerABI.Pack("executeBuy", atmIn, minDtsOut)
	backend.setCallResponse(contractAddr, buyCallData, packExecuteBuyReturn(t, big.NewInt(999)))
	sellCallData, _ := MarketMakerABI.Pack("executeSell", dtsIn, minAtmOut)
	backend.setCallResponse(contractAddr, sellCallData, packExecuteSellReturn(t, big.NewInt(400)))

	// 注意:两笔交易都会读写 backend.nextReceiptLogs,这里只关心互斥锁本身有没有生效
	// (maxConcurrentSend 是否被压到1),不关心两笔各自解析出的事件内容是否互相串扰——
	// 那属于"同一时刻最多一笔在途"这个锁语义之外的另一个问题,由锁保证的串行执行本身
	// 就避免了这种串扰,不需要额外断言。
	logEntry := buildEventLog(t, "BuyExecuted", contractAddr, keeperAddr, atmIn, big.NewInt(1234), big.NewInt(1), big.NewInt(1))
	backend.nextReceiptLogs = []*types.Log{logEntry}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = exec.ExecuteBuy(context.Background(), atmIn, minDtsOut)
	}()
	go func() {
		defer wg.Done()
		_, _ = exec.ExecuteSell(context.Background(), dtsIn, minAtmOut)
	}()
	wg.Wait()

	if backend.maxConcurrentSend > 1 {
		t.Errorf("观察到%d笔交易同时在途,互斥锁没有生效(应该串行,最多1笔)", backend.maxConcurrentSend)
	}
	if len(backend.sentTxs) != 2 {
		t.Errorf("两次调用都应该各自发出1笔交易,实际共发送%d笔", len(backend.sentTxs))
	}
}

func TestExecutor_Pause_HappyPath(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	callData, _ := MarketMakerABI.Pack("pause")
	backend.setCallResponse(contractAddr, callData, []byte{}) // pause() 无返回值

	txHash, err := exec.Pause(context.Background())
	if err != nil {
		t.Fatalf("Pause失败: %v", err)
	}
	if txHash == (common.Hash{}) {
		t.Error("Pause成功时txHash不应为空")
	}
}

func TestExecutor_Pause_SimulateFails(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	callData, _ := MarketMakerABI.Pack("pause")
	backend.setCallError(contractAddr, callData, errors.New("execution reverted: MM: not keeper"))

	_, err := exec.Pause(context.Background())
	if err == nil {
		t.Fatal("模拟失败时Pause应该报错,实际未报错")
	}
	if len(backend.sentTxs) != 0 {
		t.Errorf("模拟失败不应该广播真实交易,实际发送了%d笔", len(backend.sentTxs))
	}
}

func TestExecutor_Pause_TransactionReverted(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	callData, _ := MarketMakerABI.Pack("pause")
	backend.setCallResponse(contractAddr, callData, []byte{})
	backend.nextReceiptStatus = types.ReceiptStatusFailed

	_, err := exec.Pause(context.Background())
	if err == nil {
		t.Fatal("回执状态失败时Pause应该报错,实际未报错")
	}
}

func TestExecutor_IsKeeper(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	keeperAddr := exec.KeeperAddress()

	callData, _ := MarketMakerABI.Pack("keepers", keeperAddr)
	packedTrue, err := MarketMakerABI.Methods["keepers"].Outputs.Pack(true)
	if err != nil {
		t.Fatalf("打包keepers返回值失败: %v", err)
	}
	backend.setCallResponse(contractAddr, callData, packedTrue)

	ok, err := exec.IsKeeper(context.Background())
	if err != nil {
		t.Fatalf("IsKeeper失败: %v", err)
	}
	if !ok {
		t.Error("IsKeeper应该返回true")
	}
}

func TestExecutor_IsKeeper_NotWhitelisted(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	keeperAddr := exec.KeeperAddress()

	callData, _ := MarketMakerABI.Pack("keepers", keeperAddr)
	packedFalse, _ := MarketMakerABI.Methods["keepers"].Outputs.Pack(false)
	backend.setCallResponse(contractAddr, callData, packedFalse)

	ok, err := exec.IsKeeper(context.Background())
	if err != nil {
		t.Fatalf("IsKeeper失败: %v", err)
	}
	if ok {
		t.Error("IsKeeper应该返回false(未在白名单)")
	}
}

func TestExecutor_GetStats_HappyPath(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)

	// 12个字段全部用互不相同的值,确保 getStats 那个"按位置而不是按名字拷贝"的
	// 解析路径真出了顺序错位问题,测试一定会挂,而不是凑巧因为值相同而蒙混过关。
	want := Stats{
		TotalAtmSpentBuying:      big.NewInt(11),
		TotalDtsBoughtFromBuy:    big.NewInt(22),
		TotalDtsSpentSelling:     big.NewInt(33),
		TotalAtmReceivedFromSell: big.NewInt(44),
		BuyExecutionCount:        big.NewInt(55),
		SellExecutionCount:       big.NewInt(66),
		TotalGasCostWei:          big.NewInt(77),
		CurrentDtsPriceInAtm:     big.NewInt(88),
		CurrentAtmPriceInUsdt:    big.NewInt(99),
		LastExecutionTimestamp:   big.NewInt(110),
		IsPaused:                 true,
		FundWallet:               common.HexToAddress("0x7000000000000000000000000000000000000fw"),
	}

	packed, err := MarketMakerABI.Methods["getStats"].Outputs.Pack(want)
	if err != nil {
		t.Fatalf("打包getStats返回值失败: %v", err)
	}
	callData, _ := MarketMakerABI.Pack("getStats")
	backend.setCallResponse(contractAddr, callData, packed)

	got, err := exec.GetStats(context.Background())
	if err != nil {
		t.Fatalf("GetStats失败: %v", err)
	}

	checkBigInt := func(name string, got, want *big.Int) {
		if got.Cmp(want) != 0 {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	checkBigInt("TotalAtmSpentBuying", got.TotalAtmSpentBuying, want.TotalAtmSpentBuying)
	checkBigInt("TotalDtsBoughtFromBuy", got.TotalDtsBoughtFromBuy, want.TotalDtsBoughtFromBuy)
	checkBigInt("TotalDtsSpentSelling", got.TotalDtsSpentSelling, want.TotalDtsSpentSelling)
	checkBigInt("TotalAtmReceivedFromSell", got.TotalAtmReceivedFromSell, want.TotalAtmReceivedFromSell)
	checkBigInt("BuyExecutionCount", got.BuyExecutionCount, want.BuyExecutionCount)
	checkBigInt("SellExecutionCount", got.SellExecutionCount, want.SellExecutionCount)
	checkBigInt("TotalGasCostWei", got.TotalGasCostWei, want.TotalGasCostWei)
	checkBigInt("CurrentDtsPriceInAtm", got.CurrentDtsPriceInAtm, want.CurrentDtsPriceInAtm)
	checkBigInt("CurrentAtmPriceInUsdt", got.CurrentAtmPriceInUsdt, want.CurrentAtmPriceInUsdt)
	checkBigInt("LastExecutionTimestamp", got.LastExecutionTimestamp, want.LastExecutionTimestamp)
	if got.IsPaused != want.IsPaused {
		t.Errorf("IsPaused = %v, want %v", got.IsPaused, want.IsPaused)
	}
	if got.FundWallet != want.FundWallet {
		t.Errorf("FundWallet = %s, want %s", got.FundWallet.Hex(), want.FundWallet.Hex())
	}
}

func TestNewExecutor_NilChainID(t *testing.T) {
	backend := newFakeBackend(t)
	contractAddr := common.HexToAddress("0x9000000000000000000000000000000000000cc")
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	privHex := common.Bytes2Hex(crypto.FromECDSA(key))

	_, err = NewExecutor(backend, contractAddr, privHex, nil)
	if err == nil {
		t.Fatal("chainID为nil时应该报错,实际未报错")
	}
}

func TestExecutor_IsKeeper_CallContractFails(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	keeperAddr := exec.KeeperAddress()

	callData, _ := MarketMakerABI.Pack("keepers", keeperAddr)
	backend.setCallError(contractAddr, callData, errors.New("rpc超时"))

	_, err := exec.IsKeeper(context.Background())
	if err == nil {
		t.Fatal("keepers调用失败时IsKeeper应该报错,实际未报错")
	}
}

func TestExecutor_Owner(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	wantOwner := common.HexToAddress("0x1234567890123456789012345678901234567890")

	callData, _ := MarketMakerABI.Pack("owner")
	packed, err := MarketMakerABI.Methods["owner"].Outputs.Pack(wantOwner)
	if err != nil {
		t.Fatalf("打包owner返回值失败: %v", err)
	}
	backend.setCallResponse(contractAddr, callData, packed)

	got, err := exec.Owner(context.Background())
	if err != nil {
		t.Fatalf("Owner失败: %v", err)
	}
	if got != wantOwner {
		t.Errorf("Owner() = %s, want %s", got.Hex(), wantOwner.Hex())
	}
}

func TestExecutor_Owner_CallContractFails(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	callData, _ := MarketMakerABI.Pack("owner")
	backend.setCallError(contractAddr, callData, errors.New("rpc超时"))

	_, err := exec.Owner(context.Background())
	if err == nil {
		t.Fatal("owner调用失败时Owner应该报错,实际未报错")
	}
}

func TestExecutor_Owner_MalformedResponse(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	callData, _ := MarketMakerABI.Pack("owner")
	backend.setCallResponse(contractAddr, callData, []byte{0x01, 0x02, 0x03})

	_, err := exec.Owner(context.Background())
	if err == nil {
		t.Fatal("owner返回垃圾数据时应该报错,实际未报错")
	}
}

func TestExecutor_ExecuteBuy_WaitMinedRespectsContextTimeout(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	atmIn, minDtsOut := big.NewInt(1000), big.NewInt(1)

	callData, _ := MarketMakerABI.Pack("executeBuy", atmIn, minDtsOut)
	backend.setCallResponse(contractAddr, callData, packExecuteBuyReturn(t, big.NewInt(999)))
	backend.noReceipt = true // 交易发送成功但永远不会被"打包"

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, err := exec.ExecuteBuy(ctx, atmIn, minDtsOut)
	if err == nil {
		t.Fatal("回执一直等不到、context超时后应该报错,实际未报错")
	}
}

func TestExecutor_ExecuteSell_TransactFails(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	dtsIn, minAtmOut := big.NewInt(2000), big.NewInt(1)

	callData, _ := MarketMakerABI.Pack("executeSell", dtsIn, minAtmOut)
	backend.setCallResponse(contractAddr, callData, packExecuteSellReturn(t, big.NewInt(400)))
	backend.estimateErr = errors.New("gas估算失败: execution reverted")

	_, err := exec.ExecuteSell(context.Background(), dtsIn, minAtmOut)
	if err == nil {
		t.Fatal("构造交易阶段(gas估算)失败时ExecuteSell应该报错,实际未报错")
	}
	if len(backend.sentTxs) != 0 {
		t.Errorf("交易都没构造成功,不应该有已发送的交易,实际%d笔", len(backend.sentTxs))
	}
}

func TestExecutor_ExecuteSell_TransactionReverted(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	dtsIn, minAtmOut := big.NewInt(2000), big.NewInt(1)

	callData, _ := MarketMakerABI.Pack("executeSell", dtsIn, minAtmOut)
	backend.setCallResponse(contractAddr, callData, packExecuteSellReturn(t, big.NewInt(400)))
	backend.nextReceiptStatus = types.ReceiptStatusFailed

	_, err := exec.ExecuteSell(context.Background(), dtsIn, minAtmOut)
	if err == nil {
		t.Fatal("回执状态失败时ExecuteSell应该报错,实际未报错")
	}
}

func TestExecutor_GetStats_CallContractFails(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	callData, _ := MarketMakerABI.Pack("getStats")
	backend.setCallError(contractAddr, callData, errors.New("rpc超时"))

	_, err := exec.GetStats(context.Background())
	if err == nil {
		t.Fatal("getStats调用失败时应该报错,实际未报错")
	}
}

func TestExecutor_GetStats_MalformedResponse(t *testing.T) {
	exec, backend, contractAddr := newTestExecutor(t)
	callData, _ := MarketMakerABI.Pack("getStats")
	backend.setCallResponse(contractAddr, callData, []byte{0x01, 0x02, 0x03}) // 跟ABI编码规则对不上的垃圾数据

	_, err := exec.GetStats(context.Background())
	if err == nil {
		t.Fatal("getStats返回垃圾数据时应该报错,实际未报错")
	}
}

func TestActualGasCost(t *testing.T) {
	t.Run("正常计算GasUsed乘以EffectiveGasPrice", func(t *testing.T) {
		receipt := &types.Receipt{GasUsed: 100_000, EffectiveGasPrice: big.NewInt(3_000_000_000)}
		got := actualGasCost(receipt)
		want := big.NewInt(300_000_000_000_000)
		if got.Cmp(want) != 0 {
			t.Errorf("actualGasCost = %s, want %s", got, want)
		}
	})

	t.Run("EffectiveGasPrice为nil时返回0而不是panic", func(t *testing.T) {
		receipt := &types.Receipt{GasUsed: 100_000, EffectiveGasPrice: nil}
		got := actualGasCost(receipt)
		if got.Sign() != 0 {
			t.Errorf("actualGasCost = %s, want 0", got)
		}
	})
}

