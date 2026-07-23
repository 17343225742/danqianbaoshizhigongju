package stats

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"dts-atm-keeper/internal/chain"
)

// ExecutionRecord 是一条落库的执行记录,供(计划中的)API 模块读取展示执行历史/
// 成功率等统计。金额字段维持链上原始 wei 精度(*big.Int),代币精度换算成人类
// 可读数值是展示层的职责,不在这里做。
type ExecutionRecord struct {
	ID                            int64
	Side                          string // "buy" 或 "sell"
	TxHash                        string
	BlockNumber                   uint64
	Caller                        string
	AmountIn, AmountOut           *big.Int
	GasCostWei, ActualGasCostWei  *big.Int
	ExecutedAt, RecordedAt        time.Time
}

// RecordBuy 实现 scheduler.ExecutionRecorder。
func (s *Store) RecordBuy(ctx context.Context, result *chain.BuyResult) error {
	return s.recordExecution(ctx, "buy", result.TxHash, result.BlockNumber, result.Caller,
		result.AtmIn, result.DtsOut, result.GasCostWei, result.ActualGasCostWei, result.Timestamp)
}

// RecordSell 实现 scheduler.ExecutionRecorder,与 RecordBuy 对称。
func (s *Store) RecordSell(ctx context.Context, result *chain.SellResult) error {
	return s.recordExecution(ctx, "sell", result.TxHash, result.BlockNumber, result.Caller,
		result.DtsIn, result.AtmOut, result.GasCostWei, result.ActualGasCostWei, result.Timestamp)
}

func (s *Store) recordExecution(ctx context.Context, side string, txHash common.Hash, blockNumber uint64, caller common.Address, amountIn, amountOut, gasCostWei, actualGasCostWei, timestamp *big.Int) error {
	var executedAt int64
	if timestamp != nil {
		executedAt = timestamp.Int64()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO executions (side, tx_hash, block_number, caller, amount_in, amount_out, gas_cost_wei, actual_gas_cost_wei, executed_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		side, txHash.Hex(), blockNumber, caller.Hex(),
		bigIntStr(amountIn), bigIntStr(amountOut), bigIntStr(gasCostWei), bigIntStr(actualGasCostWei),
		executedAt, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("stats: 落库%s执行记录失败(txHash=%s): %w", side, txHash.Hex(), err)
	}
	return nil
}

// bigIntStr 防御性处理nil(正常的 chain.Executor 输出不会出现nil,但测试可能
// 构造出不完整的结构体),避免 v.String() 在 nil 上 panic。
func bigIntStr(v *big.Int) string {
	if v == nil {
		return "0"
	}
	return v.String()
}

// ListExecutions 按执行时间倒序分页查询执行记录,供(计划中的)API 模块展示
// 执行历史列表。
func (s *Store) ListExecutions(ctx context.Context, limit, offset int) ([]ExecutionRecord, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("stats: limit 必须大于0")
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, side, tx_hash, block_number, caller, amount_in, amount_out, gas_cost_wei, actual_gas_cost_wei, executed_at, created_at
		 FROM executions ORDER BY executed_at DESC, id DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("stats: 查询执行记录失败: %w", err)
	}
	defer rows.Close()

	var records []ExecutionRecord
	for rows.Next() {
		var (
			rec                                              ExecutionRecord
			amountInStr, amountOutStr, gasStr, actualGasStr   string
			executedAtUnix, createdAtUnix                     int64
		)
		if err := rows.Scan(&rec.ID, &rec.Side, &rec.TxHash, &rec.BlockNumber, &rec.Caller,
			&amountInStr, &amountOutStr, &gasStr, &actualGasStr, &executedAtUnix, &createdAtUnix); err != nil {
			return nil, fmt.Errorf("stats: 解析执行记录行失败: %w", err)
		}

		var ok bool
		if rec.AmountIn, ok = new(big.Int).SetString(amountInStr, 10); !ok {
			return nil, fmt.Errorf("stats: 执行记录(id=%d)amount_in数据损坏: %q", rec.ID, amountInStr)
		}
		if rec.AmountOut, ok = new(big.Int).SetString(amountOutStr, 10); !ok {
			return nil, fmt.Errorf("stats: 执行记录(id=%d)amount_out数据损坏: %q", rec.ID, amountOutStr)
		}
		if rec.GasCostWei, ok = new(big.Int).SetString(gasStr, 10); !ok {
			return nil, fmt.Errorf("stats: 执行记录(id=%d)gas_cost_wei数据损坏: %q", rec.ID, gasStr)
		}
		if rec.ActualGasCostWei, ok = new(big.Int).SetString(actualGasStr, 10); !ok {
			return nil, fmt.Errorf("stats: 执行记录(id=%d)actual_gas_cost_wei数据损坏: %q", rec.ID, actualGasStr)
		}
		rec.ExecutedAt = time.Unix(executedAtUnix, 0).UTC()
		rec.RecordedAt = time.Unix(createdAtUnix, 0).UTC()

		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stats: 遍历执行记录失败: %w", err)
	}
	return records, nil
}
