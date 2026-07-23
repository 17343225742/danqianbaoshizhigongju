package chain

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/ethclient"
)

// Reconnect 热切换底层RPC连接。持有 e.mu 期间执行,与 ExecuteBuy/ExecuteSell/Pause
// 互斥——这三个方法都在函数入口 Lock、返回才 Unlock,天然覆盖"模拟→发送→等回执"
// 全过程,所以复用同一把锁就能保证:一笔交易在途时不允许把连接换掉,换连接时
// 也不会有交易正在用旧连接跑到一半。不额外引入第二把锁,避免锁粒度太细导致
// "换连接卡在了 WaitMined 两次轮询的空档期"这种似是而非的竞态(见方案十一/二.1)。
//
// 新连接必须先通过"能拨通 + 链ID与配置一致"两道校验才真正替换,任一失败都保留
// 旧连接不受影响——只验证"能返回一个链ID"不够,还要求这个链ID等于期望值,
// 否则运维手滑把BSC主网RPC填成了别的链的RPC也会静默通过,后续所有调用以很
// 难排查的方式失败。
func (e *Executor) Reconnect(ctx context.Context, rpcURL string, expectedChainID *big.Int) error {
	newClient, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return fmt.Errorf("连接新RPC失败: %w", err)
	}

	gotChainID, err := newClient.ChainID(ctx)
	if err != nil {
		newClient.Close()
		return fmt.Errorf("新RPC无法查询链ID(可能连接不可用): %w", err)
	}
	if expectedChainID == nil || gotChainID.Cmp(expectedChainID) != 0 {
		newClient.Close()
		return fmt.Errorf("新RPC的链ID(%s)与期望(%v)不一致,拒绝切换", gotChainID, expectedChainID)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	// 关闭旧连接。backend 字段是接口(为了测试可注入假实现),*ethclient.Client
	// 有 Close() 但接口没声明,这里用类型断言尽力关闭,断言不成立(测试假实现)
	// 时跳过——生产环境 backend 一定是 *ethclient.Client,一定能命中。
	if closer, ok := e.backend.(interface{ Close() }); ok {
		closer.Close()
	}

	e.backend = newClient
	e.boundContract = bind.NewBoundContract(e.contractAddress, MarketMakerABI, newClient, newClient, newClient)
	return nil
}
