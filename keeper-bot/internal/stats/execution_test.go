package stats

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"

	"dts-atm-keeper/internal/chain"
)

func TestExecution_RecordBuyAndListRoundTrip(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	result := &chain.BuyResult{
		TxHash:           common.HexToHash("0xaaaa"),
		BlockNumber:      12345,
		Caller:           common.HexToAddress("0xbbbb"),
		AtmIn:            big.NewInt(1000),
		DtsOut:           big.NewInt(2000),
		GasCostWei:       big.NewInt(300),
		ActualGasCostWei: big.NewInt(310),
		Timestamp:        big.NewInt(1700000000),
	}
	if err := store.RecordBuy(ctx, result); err != nil {
		t.Fatalf("RecordBuy失败: %v", err)
	}

	records, err := store.ListExecutions(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions失败: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("应该有1条执行记录,实际%d条", len(records))
	}

	rec := records[0]
	if rec.Side != "buy" {
		t.Errorf("Side = %s, want buy", rec.Side)
	}
	if rec.TxHash != result.TxHash.Hex() {
		t.Errorf("TxHash = %s, want %s", rec.TxHash, result.TxHash.Hex())
	}
	if rec.BlockNumber != result.BlockNumber {
		t.Errorf("BlockNumber = %d, want %d", rec.BlockNumber, result.BlockNumber)
	}
	if rec.Caller != result.Caller.Hex() {
		t.Errorf("Caller = %s, want %s", rec.Caller, result.Caller.Hex())
	}
	if rec.AmountIn.Cmp(result.AtmIn) != 0 {
		t.Errorf("AmountIn = %s, want %s(应该是AtmIn)", rec.AmountIn, result.AtmIn)
	}
	if rec.AmountOut.Cmp(result.DtsOut) != 0 {
		t.Errorf("AmountOut = %s, want %s(应该是DtsOut)", rec.AmountOut, result.DtsOut)
	}
	if rec.GasCostWei.Cmp(result.GasCostWei) != 0 {
		t.Errorf("GasCostWei = %s, want %s", rec.GasCostWei, result.GasCostWei)
	}
	if rec.ActualGasCostWei.Cmp(result.ActualGasCostWei) != 0 {
		t.Errorf("ActualGasCostWei = %s, want %s", rec.ActualGasCostWei, result.ActualGasCostWei)
	}
	if rec.ExecutedAt.Unix() != result.Timestamp.Int64() {
		t.Errorf("ExecutedAt = %d, want %d", rec.ExecutedAt.Unix(), result.Timestamp.Int64())
	}
}

func TestExecution_RecordSell(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	result := &chain.SellResult{
		TxHash:           common.HexToHash("0xcccc"),
		BlockNumber:      54321,
		Caller:           common.HexToAddress("0xdddd"),
		DtsIn:            big.NewInt(3000),
		AtmOut:           big.NewInt(1500),
		GasCostWei:       big.NewInt(400),
		ActualGasCostWei: big.NewInt(410),
		Timestamp:        big.NewInt(1700000100),
	}
	if err := store.RecordSell(ctx, result); err != nil {
		t.Fatalf("RecordSell失败: %v", err)
	}

	records, err := store.ListExecutions(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions失败: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("应该有1条执行记录,实际%d条", len(records))
	}
	rec := records[0]
	if rec.Side != "sell" {
		t.Errorf("Side = %s, want sell", rec.Side)
	}
	if rec.AmountIn.Cmp(result.DtsIn) != 0 {
		t.Errorf("AmountIn = %s, want %s(应该是DtsIn)", rec.AmountIn, result.DtsIn)
	}
	if rec.AmountOut.Cmp(result.AtmOut) != 0 {
		t.Errorf("AmountOut = %s, want %s(应该是AtmOut)", rec.AmountOut, result.AtmOut)
	}
}

func TestExecution_DuplicateTxHashRejected(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	result := &chain.BuyResult{
		TxHash: common.HexToHash("0xaaaa"), BlockNumber: 1, Caller: common.HexToAddress("0xbbbb"),
		AtmIn: big.NewInt(1), DtsOut: big.NewInt(1), GasCostWei: big.NewInt(1), ActualGasCostWei: big.NewInt(1),
		Timestamp: big.NewInt(1),
	}
	if err := store.RecordBuy(ctx, result); err != nil {
		t.Fatalf("第一次RecordBuy失败: %v", err)
	}
	if err := store.RecordBuy(ctx, result); err == nil {
		t.Fatal("同一个txHash重复落库应该报错(UNIQUE冲突),实际没有报错")
	}
}

func TestExecution_NilBigIntFieldsDoNotPanic(t *testing.T) {
	// 正常的 chain.Executor 输出不会出现nil字段,但防御性地确认不会panic,
	// 而是落成"0"。
	store := newTestStore(t)
	ctx := context.Background()

	result := &chain.BuyResult{
		TxHash: common.HexToHash("0xeeee"), BlockNumber: 1, Caller: common.HexToAddress("0xffff"),
		AtmIn: nil, DtsOut: nil, GasCostWei: nil, ActualGasCostWei: nil, Timestamp: nil,
	}
	if err := store.RecordBuy(ctx, result); err != nil {
		t.Fatalf("nil字段不应该导致RecordBuy报错: %v", err)
	}

	records, err := store.ListExecutions(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions失败: %v", err)
	}
	if len(records) != 1 || records[0].AmountIn.Sign() != 0 {
		t.Errorf("nil的AmountIn应该落成0,实际记录=%+v", records)
	}
}

func TestExecution_ListOrderedByExecutedAtDescending(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	mk := func(hash string, ts int64) *chain.BuyResult {
		return &chain.BuyResult{
			TxHash: common.HexToHash(hash), BlockNumber: 1, Caller: common.HexToAddress("0x01"),
			AtmIn: big.NewInt(1), DtsOut: big.NewInt(1), GasCostWei: big.NewInt(1), ActualGasCostWei: big.NewInt(1),
			Timestamp: big.NewInt(ts),
		}
	}
	if err := store.RecordBuy(ctx, mk("0x01", 100)); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordBuy(ctx, mk("0x02", 300)); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordBuy(ctx, mk("0x03", 200)); err != nil {
		t.Fatal(err)
	}

	records, err := store.ListExecutions(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions失败: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("应该有3条记录,实际%d条", len(records))
	}
	wantOrder := []int64{300, 200, 100}
	for i, want := range wantOrder {
		if records[i].ExecutedAt.Unix() != want {
			t.Errorf("第%d条记录 ExecutedAt = %d, want %d(应该按执行时间倒序)", i, records[i].ExecutedAt.Unix(), want)
		}
	}
}

func TestExecution_ListRespectsLimitAndOffset(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	for i := range int64(5) {
		result := &chain.BuyResult{
			TxHash: common.BigToHash(big.NewInt(i + 1)), BlockNumber: 1, Caller: common.HexToAddress("0x01"),
			AtmIn: big.NewInt(1), DtsOut: big.NewInt(1), GasCostWei: big.NewInt(1), ActualGasCostWei: big.NewInt(1),
			Timestamp: big.NewInt(i),
		}
		if err := store.RecordBuy(ctx, result); err != nil {
			t.Fatal(err)
		}
	}

	page1, err := store.ListExecutions(ctx, 2, 0)
	if err != nil {
		t.Fatalf("查询第1页失败: %v", err)
	}
	if len(page1) != 2 {
		t.Errorf("第1页应该有2条,实际%d条", len(page1))
	}

	page2, err := store.ListExecutions(ctx, 2, 2)
	if err != nil {
		t.Fatalf("查询第2页失败: %v", err)
	}
	if len(page2) != 2 {
		t.Errorf("第2页应该有2条,实际%d条", len(page2))
	}
	if page1[0].ExecutedAt.Equal(page2[0].ExecutedAt) {
		t.Error("第1页和第2页不应该重复")
	}
}

func TestExecution_ListRejectsNonPositiveLimit(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.ListExecutions(context.Background(), 0, 0); err == nil {
		t.Fatal("limit<=0应该报错")
	}
}

func TestExecution_CorruptedAmountReturnsError(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	_, err := store.db.ExecContext(ctx,
		`INSERT INTO executions (side, tx_hash, block_number, caller, amount_in, amount_out, gas_cost_wei, actual_gas_cost_wei, executed_at, created_at)
		 VALUES ('buy', '0xdead', 1, '0x01', 'not-a-number', '1', '1', '1', 0, 0)`,
	)
	if err != nil {
		t.Fatalf("写入损坏数据失败: %v", err)
	}

	if _, err := store.ListExecutions(ctx, 10, 0); err == nil {
		t.Fatal("amount_in数据损坏时应该报错,实际没有报错")
	}
}

func TestExecution_CorruptedFieldsEachReturnError(t *testing.T) {
	// amount_in 的损坏检测已经在上面测过,这里补齐 amount_out/gas_cost_wei/
	// actual_gas_cost_wei 三个字段各自损坏时也都能被 ListExecutions 捕获——
	// 四个字段的解析是各自独立的 if 分支,只测其中一个不能代表另外三个也对。
	cases := []struct {
		name    string
		columns string
	}{
		{"amount_out损坏", "'buy', '0x01', 1, '0xaa', '1', 'bad', '1', '1', 0, 0"},
		{"gas_cost_wei损坏", "'buy', '0x02', 1, '0xaa', '1', '1', 'bad', '1', 0, 0"},
		{"actual_gas_cost_wei损坏", "'buy', '0x03', 1, '0xaa', '1', '1', '1', 'bad', 0, 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t)
			ctx := context.Background()
			_, err := store.db.ExecContext(ctx,
				`INSERT INTO executions (side, tx_hash, block_number, caller, amount_in, amount_out, gas_cost_wei, actual_gas_cost_wei, executed_at, created_at) VALUES (`+tc.columns+`)`,
			)
			if err != nil {
				t.Fatalf("写入损坏数据失败: %v", err)
			}
			if _, err := store.ListExecutions(ctx, 10, 0); err == nil {
				t.Fatalf("%s时应该报错,实际没有报错", tc.name)
			}
		})
	}
}
