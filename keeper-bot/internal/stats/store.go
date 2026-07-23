// Package stats 是 Keeper 的 SQLite 落库层:基准价历史、执行记录(买入/卖出)、
// 价格快照(供多周期K线聚合使用)。
//
// 本包全部通过 Go 结构化接口对接 Scheduler(BaselineStore/ExecutionRecorder/
// PriceRecorder),不需要 Scheduler 包反过来依赖本包,两边可以独立开发/测试。
package stats

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store 是本包对外暴露的唯一类型,持有一个 SQLite 连接。
type Store struct {
	db *sql.DB
}

// Open 打开(或创建)指定路径的 SQLite 数据库并执行 schema 迁移。path 传 ":memory:"
// 时使用纯内存数据库(单测用)。
//
// 连接池固定为单连接(SetMaxOpenConns(1)):SQLite 本身不支持真正的并发写入,这个
// 项目分钟级到小时级的调控频率下,单连接串行访问带来的吞吐损失完全可以接受,换来
// 的是彻底避免"database is locked"这类并发写入冲突——对内存数据库还有另一层意义:
// modernc.org/sqlite 的":memory:"数据库是"每条连接各自一个独立实例",连接池一旦
// 开出第二条连接就会看到一个空数据库,固定单连接顺带避免了这个坑。
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("stats: 创建数据库目录失败(%s): %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("stats: 打开数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("stats: 初始化schema失败: %w", err)
	}

	return &Store{db: db}, nil
}

// Close 关闭底层数据库连接。
func (s *Store) Close() error {
	return s.db.Close()
}
