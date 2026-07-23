package chain

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"
	"strings"
	"sync"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

// Backend 是 Executor 依赖的链交互能力,等价于 bind.ContractBackend(读+写+过滤日志)
// 再加上 bind.WaitMined 需要的 TransactionReceipt——*ethclient.Client 天然满足这个接口。
// 单独声明这个组合接口(而不是直接在函数签名里写 *ethclient.Client)是为了单测时
// 用一个假实现覆盖"模拟失败就不广播真实交易""交易被mine但revert""事件解析"等分支,
// 不需要起真实节点/fork。
type Backend interface {
	bind.ContractBackend
	bind.DeployBackend
}

// Executor 是 Chain/Executor 模块的核心:接收 Strategy 层给出的具体买卖指令,
// 负责"模拟(eth_call)→真实发送→等回执→从事件解析出链上权威成交结果"全链路,
// 并用互斥锁保证同一时刻最多一笔交易在途。
//
// 不引入企业级 nonce manager 的理由:这个项目是分钟级到小时级的调控频率,
// 互斥锁天然保证不会有第二笔交易在第一笔确认前就被构造出来,每次都让
// bind 自动取 pending nonce 已经足够。这个简化是刻意的,不是遗漏——合约
// 没有硬上限,一旦并发发送导致 nonce 冲突或重复下单,后果是资金地址被
// 超预期地连续兑换,风险不对称,宁可保守串行。
type Executor struct {
	backend         Backend
	contractAddress common.Address
	boundContract   *bind.BoundContract
	baseAuth        bind.TransactOpts // 模板:每次调用拷贝一份、按需设置 Context,不直接改这个共享值
	keeperAddress   common.Address

	mu sync.Mutex
}

// NewExecutor 用 keeper 私钥(十六进制,可带或不带0x前缀)创建 Executor。
// 这把私钥唯一权限是调用 executeBuy/executeSell/pause,不持有资金地址私钥——
// 泄露的爆炸半径已经在 docs/deployment-checklist.md 里明确记录。
func NewExecutor(backend Backend, contractAddress common.Address, privateKeyHex string, chainID *big.Int) (*Executor, error) {
	privateKeyHex = strings.TrimPrefix(privateKeyHex, "0x")
	privateKey, err := crypto.HexToECDSA(privateKeyHex)
	if err != nil {
		return nil, fmt.Errorf("解析 keeper 私钥失败: %w", err)
	}
	publicKey, ok := privateKey.Public().(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("keeper 私钥派生公钥失败")
	}
	keeperAddress := crypto.PubkeyToAddress(*publicKey)

	auth, err := bind.NewKeyedTransactorWithChainID(privateKey, chainID)
	if err != nil {
		return nil, fmt.Errorf("创建交易签名器失败: %w", err)
	}

	return &Executor{
		backend:         backend,
		contractAddress: contractAddress,
		boundContract:   bind.NewBoundContract(contractAddress, MarketMakerABI, backend, backend, backend),
		baseAuth:        *auth,
		keeperAddress:   keeperAddress,
	}, nil
}

// KeeperAddress 返回本 Executor 用于签名的地址,便于启动时日志确认、
// 或供调用方核对这个地址是否已经被 owner 加入合约的 keeper 白名单(见 IsKeeper)。
func (e *Executor) KeeperAddress() common.Address { return e.keeperAddress }

// IsKeeper 查询这个 Executor 的签名地址是否已经在合约的 keeper 白名单里。
// 建议 Scheduler 启动时调用一次,返回 false 就立即告警,而不是等第一笔真实
// 调控尝试(模拟阶段必然失败)时才发现权限没配置对。
func (e *Executor) IsKeeper(ctx context.Context) (bool, error) {
	var out []any
	if err := e.boundContract.Call(&bind.CallOpts{Context: ctx}, &out, "keepers", e.keeperAddress); err != nil {
		return false, fmt.Errorf("查询 keeper 白名单失败: %w", err)
	}
	if len(out) != 1 {
		return false, fmt.Errorf("keepers 返回值数量异常: %d", len(out))
	}
	enabled, ok := out[0].(bool)
	if !ok {
		return false, fmt.Errorf("keepers 返回值类型异常")
	}
	return enabled, nil
}

// Owner 查询合约当前的 owner 地址。供(计划中的)API 模块做 SIWE 鉴权时用——
// 参数修改接口只信任 owner 或 fundWallet(见 GetStats().FundWallet)发起的签名,
// 不能任何连接钱包的地址都能改调控参数。
func (e *Executor) Owner(ctx context.Context) (common.Address, error) {
	var out []any
	if err := e.boundContract.Call(&bind.CallOpts{Context: ctx}, &out, "owner"); err != nil {
		return common.Address{}, fmt.Errorf("查询合约owner失败: %w", err)
	}
	if len(out) != 1 {
		return common.Address{}, fmt.Errorf("owner 返回值数量异常: %d", len(out))
	}
	addr, ok := out[0].(common.Address)
	if !ok {
		return common.Address{}, fmt.Errorf("owner 返回值类型异常")
	}
	return addr, nil
}

// ExecuteBuy 用 ATM 买入 DTS。流程:①用 eth_call 模拟一次(不花真实gas),模拟失败
// (没在keeper白名单/合约被暂停/滑点不满足等)直接返回错误,不广播一笔注定revert的
// 交易;②模拟通过才真正签名发送;③等待回执;④回执状态非成功也报错(模拟通过不代表
// 广播时链上状态没变,例如刚好被暂停或被抢先交易);⑤从 BuyExecuted 事件解析链上
// 真实成交结果——不信任模拟阶段的预估返回值,因为链上状态可能在模拟和广播之间变化,
// 这跟合约自己"用余额差值而不是nominal amount记账"是同一个原则的延伸。
func (e *Executor) ExecuteBuy(ctx context.Context, atmAmountIn, minDtsOut *big.Int) (*BuyResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.simulate(ctx, "executeBuy", atmAmountIn, minDtsOut); err != nil {
		return nil, fmt.Errorf("模拟 executeBuy 失败,已阻止发送真实交易: %w", err)
	}

	auth := e.baseAuth
	auth.Context = ctx
	tx, err := e.boundContract.Transact(&auth, "executeBuy", atmAmountIn, minDtsOut)
	if err != nil {
		return nil, fmt.Errorf("发送 executeBuy 交易失败: %w", err)
	}

	receipt, err := bind.WaitMined(ctx, e.backend, tx)
	if err != nil {
		return nil, fmt.Errorf("等待 executeBuy 交易回执失败(txHash=%s): %w", tx.Hash().Hex(), err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return nil, fmt.Errorf("executeBuy 交易已上链但执行失败(revert),txHash=%s", tx.Hash().Hex())
	}

	var event BuyResult
	if err := decodeExecutedLog(e.boundContract, receipt, "BuyExecuted", &event); err != nil {
		return nil, fmt.Errorf("executeBuy 交易成功但解析 BuyExecuted 事件失败(txHash=%s): %w", tx.Hash().Hex(), err)
	}
	event.TxHash = tx.Hash()
	event.BlockNumber = receipt.BlockNumber.Uint64()
	event.ActualGasCostWei = actualGasCost(receipt)
	return &event, nil
}

// ExecuteSell 卖出 DTS 得到 ATM,逻辑与 ExecuteBuy 完全对称。
func (e *Executor) ExecuteSell(ctx context.Context, dtsAmountIn, minAtmOut *big.Int) (*SellResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.simulate(ctx, "executeSell", dtsAmountIn, minAtmOut); err != nil {
		return nil, fmt.Errorf("模拟 executeSell 失败,已阻止发送真实交易: %w", err)
	}

	auth := e.baseAuth
	auth.Context = ctx
	tx, err := e.boundContract.Transact(&auth, "executeSell", dtsAmountIn, minAtmOut)
	if err != nil {
		return nil, fmt.Errorf("发送 executeSell 交易失败: %w", err)
	}

	receipt, err := bind.WaitMined(ctx, e.backend, tx)
	if err != nil {
		return nil, fmt.Errorf("等待 executeSell 交易回执失败(txHash=%s): %w", tx.Hash().Hex(), err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return nil, fmt.Errorf("executeSell 交易已上链但执行失败(revert),txHash=%s", tx.Hash().Hex())
	}

	var event SellResult
	if err := decodeExecutedLog(e.boundContract, receipt, "SellExecuted", &event); err != nil {
		return nil, fmt.Errorf("executeSell 交易成功但解析 SellExecuted 事件失败(txHash=%s): %w", tx.Hash().Hex(), err)
	}
	event.TxHash = tx.Hash()
	event.BlockNumber = receipt.BlockNumber.Uint64()
	event.ActualGasCostWei = actualGasCost(receipt)
	return &event, nil
}

// Pause 触发合约的紧急暂停。keeper 和 owner 都有权限调用(见合约 onlyKeeperOrOwner),
// 是 Keeper 自身检测到异常时的自我保护开关。unpause 只有 owner 能做,不在本模块暴露——
// 恢复运行需要人工确认异常已排除,不应该由 Keeper 自动完成。
func (e *Executor) Pause(ctx context.Context) (common.Hash, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.simulate(ctx, "pause"); err != nil {
		return common.Hash{}, fmt.Errorf("模拟 pause 失败,已阻止发送真实交易: %w", err)
	}

	auth := e.baseAuth
	auth.Context = ctx
	tx, err := e.boundContract.Transact(&auth, "pause")
	if err != nil {
		return common.Hash{}, fmt.Errorf("发送 pause 交易失败: %w", err)
	}

	receipt, err := bind.WaitMined(ctx, e.backend, tx)
	if err != nil {
		return common.Hash{}, fmt.Errorf("等待 pause 交易回执失败(txHash=%s): %w", tx.Hash().Hex(), err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return common.Hash{}, fmt.Errorf("pause 交易已上链但执行失败(revert),txHash=%s", tx.Hash().Hex())
	}
	return tx.Hash(), nil
}

// GetStats 读取合约的 getStats()。只读、不加互斥锁——和正在进行的买卖交易并发读取
// 是安全的,不需要跟 mu 抢锁。
func (e *Executor) GetStats(ctx context.Context) (*Stats, error) {
	data, err := MarketMakerABI.Pack("getStats")
	if err != nil {
		return nil, fmt.Errorf("打包 getStats 调用失败: %w", err)
	}
	raw, err := e.backend.CallContract(ctx, ethereum.CallMsg{To: &e.contractAddress, Data: data}, nil)
	if err != nil {
		return nil, fmt.Errorf("调用 getStats 失败: %w", err)
	}

	// getStats 只有一个具名的 tuple 返回值(参数名"s"),go-ethereum 的 abi 包对
	// "单个输出参数、类型本身是tuple"这种情况的解包规则是把整个 tuple 塞进目标
	// 结构体的第一个字段,所以这里用一个只含一个字段 S 的包装结构体接收,而不是
	// 直接把 Stats 的字段摊平传进去(那样会解析失败)。
	//
	// 重要:go-ethereum 这里是按【字段位置】而不是按名字把 tuple 的每个 component
	// 拷贝进下面这个 S 结构体(setStruct 内部用 src.Field(i)/dst.Field(i) 按下标对应),
	// 所以 S 里字段的声明顺序必须跟合约 MarketMakerStats 结构体里字段的顺序
	// (也就是 ABI JSON 里 getStats.outputs[0].components 数组的顺序)逐一对应,
	// 顺序错了不会报错,只会把值静默地塞进错误的字段——日后合约结构体顺序有变,
	// 这里也必须同步改,不能只靠字段名字对不对来判断。
	var result struct {
		S struct {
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
	}
	if err := MarketMakerABI.UnpackIntoInterface(&result, "getStats", raw); err != nil {
		return nil, fmt.Errorf("解析 getStats 返回值失败: %w", err)
	}

	return &Stats{
		TotalAtmSpentBuying:      result.S.TotalAtmSpentBuying,
		TotalDtsBoughtFromBuy:    result.S.TotalDtsBoughtFromBuy,
		TotalDtsSpentSelling:     result.S.TotalDtsSpentSelling,
		TotalAtmReceivedFromSell: result.S.TotalAtmReceivedFromSell,
		BuyExecutionCount:        result.S.BuyExecutionCount,
		SellExecutionCount:       result.S.SellExecutionCount,
		TotalGasCostWei:          result.S.TotalGasCostWei,
		CurrentDtsPriceInAtm:     result.S.CurrentDtsPriceInAtm,
		CurrentAtmPriceInUsdt:    result.S.CurrentAtmPriceInUsdt,
		LastExecutionTimestamp:   result.S.LastExecutionTimestamp,
		IsPaused:                 result.S.IsPaused,
		FundWallet:               result.S.FundWallet,
	}, nil
}

// simulate 用 eth_call 模拟一次调用(用 keeper 地址作为 From,和真实发送时的
// msg.sender 一致),只关心会不会 revert,不使用返回值——真实成交结果一律以
// 交易上链后解析事件为准(见 ExecuteBuy 顶部注释)。这一步能在不花真实gas的
// 前提下挡住"没在白名单""合约被暂停""滑点不满足"等场景,避免广播一笔
// 注定失败的交易占用 nonce、浪费 gas。
func (e *Executor) simulate(ctx context.Context, method string, args ...any) error {
	var out []any
	opts := &bind.CallOpts{From: e.keeperAddress, Context: ctx}
	return e.boundContract.Call(opts, &out, method, args...)
}

// decodeExecutedLog 从交易回执的日志里找到指定名字的事件并解码进 out。
// 用事件而不是模拟阶段的返回值作为权威数据源,原因见 ExecuteBuy 顶部注释。
func decodeExecutedLog(boundContract *bind.BoundContract, receipt *types.Receipt, eventName string, out any) error {
	eventID := MarketMakerABI.Events[eventName].ID
	for _, l := range receipt.Logs {
		if l == nil || len(l.Topics) == 0 || l.Topics[0] != eventID {
			continue
		}
		return boundContract.UnpackLog(out, eventName, *l)
	}
	return fmt.Errorf("回执日志里没有找到 %s 事件", eventName)
}

// actualGasCost 用回执里 GasUsed*EffectiveGasPrice 算出这笔交易真实花费的 gas 成本——
// 这是"权威 gas 口径以 Keeper 计算为准"(实现方案第五节)的落地,比合约自己用
// gasleft() 差值估算的近似值更准确。
func actualGasCost(receipt *types.Receipt) *big.Int {
	if receipt.EffectiveGasPrice == nil {
		return new(big.Int)
	}
	return new(big.Int).Mul(new(big.Int).SetUint64(receipt.GasUsed), receipt.EffectiveGasPrice)
}
