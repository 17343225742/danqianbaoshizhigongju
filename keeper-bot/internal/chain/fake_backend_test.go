package chain

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"testing"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// fakeBackend 实现 Backend 接口,把真实节点交互换成可编排的固定行为,覆盖
// "模拟失败就不广播真实交易""交易被mine但revert""解析BuyExecuted/SellExecuted
// 事件"等分支,不需要起真实节点/fork就能验证 Executor 自己的编排逻辑。
type fakeBackend struct {
	t *testing.T

	mu sync.Mutex

	code []byte // CodeAt/PendingCodeAt 返回值,非空代表"这个地址有合约代码"

	callResponses map[string][]byte // key: 合约地址+4字节选择器
	callErrs      map[string]error

	nonce       uint64
	gasTipCap   *big.Int
	gasPrice    *big.Int
	estimateGas uint64
	estimateErr error
	baseFee     *big.Int // 非nil触发EIP-1559动态费交易路径,BSC现在默认支持

	sendErr error
	sentTxs []*types.Transaction
	noReceipt bool // true 时 SendTransaction 成功但不登记回执,模拟"一直不被打包"

	// 下一笔通过 SendTransaction 广播的交易,会按这几个字段自动生成对应回执。
	nextReceiptStatus      uint64
	nextReceiptLogs        []*types.Log
	nextReceiptGasUsed     uint64
	nextReceiptGasPrice    *big.Int
	nextReceiptBlockNumber uint64

	receipts map[common.Hash]*types.Receipt

	concurrentSendCount int32
	maxConcurrentSend   int32
	sendDelay           bool // 用于互斥锁测试:故意在SendTransaction里制造窗口期
}

func newFakeBackend(t *testing.T) *fakeBackend {
	t.Helper()
	return &fakeBackend{
		t:                      t,
		code:                   []byte{0x60, 0x80},
		callResponses:          map[string][]byte{},
		callErrs:               map[string]error{},
		gasTipCap:              big.NewInt(1_000_000_000),
		gasPrice:               big.NewInt(3_000_000_000),
		estimateGas:            200_000,
		baseFee:                big.NewInt(1_000_000_000),
		nextReceiptStatus:      types.ReceiptStatusSuccessful,
		nextReceiptGasUsed:     100_000,
		nextReceiptGasPrice:    big.NewInt(3_000_000_000),
		nextReceiptBlockNumber: 12_345,
		receipts:               map[common.Hash]*types.Receipt{},
	}
}

// fakeCallKey 用"合约地址+4字节选择器"标识一次只读调用——本包用到的方法
// (executeBuy/executeSell/pause 的模拟调用、keepers、getStats)互不重名,
// 选择器足以唯一定位。
func fakeCallKey(contract common.Address, data []byte) string {
	if len(data) < 4 {
		return contract.Hex() + "|short"
	}
	return contract.Hex() + "|" + fmt.Sprintf("%x", data[:4])
}

func (b *fakeBackend) setCallResponse(contract common.Address, data []byte, resp []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.callResponses[fakeCallKey(contract, data)] = resp
}

func (b *fakeBackend) setCallError(contract common.Address, data []byte, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.callErrs[fakeCallKey(contract, data)] = err
}

func (b *fakeBackend) CodeAt(_ context.Context, _ common.Address, _ *big.Int) ([]byte, error) {
	return b.code, nil
}

func (b *fakeBackend) PendingCodeAt(_ context.Context, _ common.Address) ([]byte, error) {
	return b.code, nil
}

func (b *fakeBackend) CallContract(_ context.Context, call ethereum.CallMsg, _ *big.Int) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := fakeCallKey(*call.To, call.Data)
	if err, ok := b.callErrs[k]; ok {
		return nil, err
	}
	if resp, ok := b.callResponses[k]; ok {
		return resp, nil
	}
	return nil, fmt.Errorf("fakeBackend: 未配置CallContract响应 contract=%s data=%x", call.To.Hex(), call.Data)
}

func (b *fakeBackend) HeaderByNumber(_ context.Context, _ *big.Int) (*types.Header, error) {
	return &types.Header{BaseFee: b.baseFee, Number: big.NewInt(1)}, nil
}

func (b *fakeBackend) PendingNonceAt(_ context.Context, _ common.Address) (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.nonce, nil
}

func (b *fakeBackend) SuggestGasPrice(_ context.Context) (*big.Int, error) {
	return b.gasPrice, nil
}

func (b *fakeBackend) SuggestGasTipCap(_ context.Context) (*big.Int, error) {
	return b.gasTipCap, nil
}

func (b *fakeBackend) EstimateGas(_ context.Context, _ ethereum.CallMsg) (uint64, error) {
	if b.estimateErr != nil {
		return 0, b.estimateErr
	}
	return b.estimateGas, nil
}

// SendTransaction 先制造一个小窗口期:原子递增在途计数、更新观察到的峰值,
// 睡一小会再递减——如果 Executor 没有用互斥锁把 ExecuteBuy/ExecuteSell/Pause
// 串行化,两次并发调用会在这里同时"在途",maxConcurrentSend 就会被观察到 >1。
func (b *fakeBackend) SendTransaction(_ context.Context, tx *types.Transaction) error {
	b.mu.Lock()
	b.concurrentSendCount++
	if b.concurrentSendCount > b.maxConcurrentSend {
		b.maxConcurrentSend = b.concurrentSendCount
	}
	delay := b.sendDelay
	sendErr := b.sendErr
	b.mu.Unlock()

	if delay {
		time.Sleep(30 * time.Millisecond)
	}

	b.mu.Lock()
	b.concurrentSendCount--
	b.mu.Unlock()

	if sendErr != nil {
		return sendErr
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.sentTxs = append(b.sentTxs, tx)
	b.nonce++
	if b.noReceipt {
		// 故意不登记回执,模拟"交易已发送但一直没被打包"的场景,
		// 配合调用方传一个短超时的 context 测试 WaitMined 超时报错路径。
		return nil
	}
	b.receipts[tx.Hash()] = &types.Receipt{
		Status:            b.nextReceiptStatus,
		Logs:              b.nextReceiptLogs,
		GasUsed:           b.nextReceiptGasUsed,
		EffectiveGasPrice: b.nextReceiptGasPrice,
		BlockNumber:       new(big.Int).SetUint64(b.nextReceiptBlockNumber),
		TxHash:            tx.Hash(),
	}
	return nil
}

func (b *fakeBackend) FilterLogs(_ context.Context, _ ethereum.FilterQuery) ([]types.Log, error) {
	return nil, errors.New("fakeBackend: FilterLogs 未实现(Executor 不依赖它,解析事件走 receipt.Logs)")
}

func (b *fakeBackend) SubscribeFilterLogs(_ context.Context, _ ethereum.FilterQuery, _ chan<- types.Log) (ethereum.Subscription, error) {
	return nil, errors.New("fakeBackend: SubscribeFilterLogs 未实现(Executor 不依赖它)")
}

func (b *fakeBackend) TransactionReceipt(_ context.Context, txHash common.Hash) (*types.Receipt, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if r, ok := b.receipts[txHash]; ok {
		return r, nil
	}
	return nil, ethereum.NotFound
}
