package stats

import (
	"context"
	"testing"
)

// 以下这组测试统一验证:数据库连接已经关闭之后,各个方法应该把驱动层的错误
// 原样报出来,而不是panic或者悄悄返回一个看起来正常的空结果——这类真实的
// 连接层错误(网络盘挂了、进程被杀导致连接失效等)很难在不破坏driver内部结构
// 的前提下精确构造,"关闭后再调用"是能可靠触发同一类错误分支、成本又最低的方式。

func TestGetBaseline_ErrorsAfterClose(t *testing.T) {
	store := newTestStore(t)
	store.Close()
	if _, _, err := store.GetBaseline(context.Background(), 1); err == nil {
		t.Fatal("数据库已关闭时GetBaseline应该报错")
	}
}

func TestSaveBaseline_ErrorsAfterClose(t *testing.T) {
	store := newTestStore(t)
	store.Close()
	if err := store.SaveBaseline(context.Background(), 1, testAnchor("100", "2", "0.05", "0.05")); err == nil {
		t.Fatal("数据库已关闭时SaveBaseline应该报错")
	}
}

func TestRecordSnapshot_ErrorsAfterClose(t *testing.T) {
	store := newTestStore(t)
	store.Close()
	if err := store.RecordSnapshot(context.Background(), d("100"), d("2"), "onchain", fixedTime(0)); err == nil {
		t.Fatal("数据库已关闭时RecordSnapshot应该报错")
	}
}

func TestGetSnapshots_ErrorsAfterClose(t *testing.T) {
	store := newTestStore(t)
	store.Close()
	if _, err := store.GetSnapshots(context.Background(), fixedTime(0), fixedTime(100)); err == nil {
		t.Fatal("数据库已关闭时GetSnapshots应该报错")
	}
}

func TestListExecutions_ErrorsAfterClose(t *testing.T) {
	store := newTestStore(t)
	store.Close()
	if _, err := store.ListExecutions(context.Background(), 10, 0); err == nil {
		t.Fatal("数据库已关闭时ListExecutions应该报错")
	}
}
