package stats

import (
	"context"
	"os"
	"testing"
	"time"
)

func fixedTime(unixSec int64) time.Time {
	return time.Unix(unixSec, 0).UTC()
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open失败: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestOpen_CreatesSchemaAndIsUsable(t *testing.T) {
	store := newTestStore(t)

	// schema建好之后,三张表都应该能正常读写,不报"no such table"。
	if _, ok, err := store.GetBaseline(context.Background(), 1); err != nil || ok {
		t.Fatalf("空库查询基准价应该返回ok=false且无错误,实际ok=%v err=%v", ok, err)
	}
	if err := store.RecordSnapshot(context.Background(), d("100"), d("2"), "onchain", fixedTime(0)); err != nil {
		t.Fatalf("记录价格快照失败: %v", err)
	}
	records, err := store.ListExecutions(context.Background(), 10, 0)
	if err != nil {
		t.Fatalf("查询执行记录失败: %v", err)
	}
	if len(records) != 0 {
		t.Errorf("空库应该没有执行记录,实际%d条", len(records))
	}
}

func TestOpen_IdempotentAcrossReopen(t *testing.T) {
	// 建表用 CREATE TABLE IF NOT EXISTS,对同一个文件多次 Open 不应该报错
	// (模拟 Keeper 进程重启后重新打开同一个数据库文件)。
	dir := t.TempDir()
	path := dir + "/keeper.db"

	store1, err := Open(path)
	if err != nil {
		t.Fatalf("第一次Open失败: %v", err)
	}
	want := testAnchor("100", "2", "0.05", "0.05")
	if err := store1.SaveBaseline(context.Background(), 1, want); err != nil {
		t.Fatalf("保存基准价失败: %v", err)
	}
	if err := store1.Close(); err != nil {
		t.Fatalf("关闭数据库失败: %v", err)
	}

	store2, err := Open(path)
	if err != nil {
		t.Fatalf("第二次Open(重启场景)失败: %v", err)
	}
	defer store2.Close()

	got, ok, err := store2.GetBaseline(context.Background(), 1)
	if err != nil {
		t.Fatalf("读取基准价失败: %v", err)
	}
	if !ok || !got.DtsInAtm.Equal(want.DtsInAtm) {
		t.Errorf("重新打开后应该读到之前存的基准价,实际ok=%v got=%+v", ok, got)
	}
}

func TestOpen_CreatesParentDirectory(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/nested/subdir/keeper.db"

	store, err := Open(path)
	if err != nil {
		t.Fatalf("父目录不存在时Open应该自动创建,实际报错: %v", err)
	}
	store.Close()
}

func TestOpen_MkdirFailsWhenPathComponentIsFile(t *testing.T) {
	// 故意让路径的中间一段已经是个普通文件(不是目录),MkdirAll 必然失败,
	// 验证 Open 会把这个错误原样包装报出来,而不是继续往下走出现更奇怪的报错。
	dir := t.TempDir()
	blockerPath := dir + "/blocker"
	if err := os.WriteFile(blockerPath, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("准备测试文件失败: %v", err)
	}

	_, err := Open(blockerPath + "/sub/keeper.db")
	if err == nil {
		t.Fatal("路径中间段是文件而非目录时,Open应该报错,实际没有报错")
	}
}
