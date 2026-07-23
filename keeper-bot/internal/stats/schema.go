package stats

// schemaSQL 是本模块用到的全部表结构,Open() 时执行一次(IF NOT EXISTS,幂等)。
//
// 金额/价格类字段一律用 TEXT 存储 decimal.Decimal 的原始十进制字符串(String()),
// 不用 REAL——这是"不用 float 表示金额"这个项目级约定在持久化层的延续,避免
// float64 精度丢失污染统计口径。代价是 SQL 层面不能直接对这些字段做 MIN/MAX/
// 排序比较(TEXT 的字典序不等于数值序,例如 "10.5" 字典序小于 "9.5"),所以
// K线聚合(见 kline.go)故意不在 SQL 里做,而是取出原始快照后在 Go 里用
// decimal.Decimal 的 Cmp 比较——正确性优先于让 SQL 多干一点活。
//
// ⚠️ baselines 表结构变更须知:CREATE TABLE IF NOT EXISTS 对已存在的表不会
// 自动加新列。这个改动落地时,本地 data/keeper.db 如果已经用旧schema建过
// baselines 表,必须删除该文件重新建(项目目前没有真实生产数据,这是当前
// 阶段最简单安全的做法,不写迁移脚本)。
const schemaSQL = `
CREATE TABLE IF NOT EXISTS baselines (
	day_key     INTEGER PRIMARY KEY,
	price       TEXT NOT NULL, -- DTS/ATM 锚点(字段名保留兼容既有代码引用习惯)
	atm_in_usdt TEXT NOT NULL, -- ATM/USDT 锚点(金本位)
	up_pct      TEXT NOT NULL, -- 当日随机选定、全天不变的上涨阈值
	down_pct    TEXT NOT NULL, -- 当日随机选定、全天不变的下跌阈值
	created_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS executions (
	id                  INTEGER PRIMARY KEY AUTOINCREMENT,
	side                TEXT NOT NULL CHECK (side IN ('buy', 'sell')),
	tx_hash             TEXT NOT NULL UNIQUE,
	block_number        INTEGER NOT NULL,
	caller              TEXT NOT NULL,
	amount_in           TEXT NOT NULL,
	amount_out          TEXT NOT NULL,
	gas_cost_wei        TEXT NOT NULL,
	actual_gas_cost_wei TEXT NOT NULL,
	executed_at         INTEGER NOT NULL,
	created_at          INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_executions_executed_at ON executions (executed_at);

CREATE TABLE IF NOT EXISTS price_snapshots (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	dts_in_atm  TEXT NOT NULL,
	atm_in_usdt TEXT NOT NULL,
	source      TEXT NOT NULL,
	captured_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_price_snapshots_captured_at ON price_snapshots (captured_at);
`
