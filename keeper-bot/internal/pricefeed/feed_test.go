package pricefeed

import (
	"context"
	"errors"
	"testing"

	"github.com/shopspring/decimal"
)

type stubSource struct {
	name  string
	price Price
	err   error
}

func (s stubSource) Name() string { return s.name }
func (s stubSource) GetPrice(_ context.Context) (Price, error) {
	return s.price, s.err
}

func TestNewFeed_EmptySourcesRejected(t *testing.T) {
	_, err := NewFeed()
	if err == nil {
		t.Fatal("空源列表应该返回错误,实际未报错")
	}
}

func TestFeed_PrimarySucceeds(t *testing.T) {
	primary := stubSource{name: "ave", price: Price{DtsInAtm: decimal.RequireFromString("0.5")}}
	fallback := stubSource{name: "onchain", price: Price{DtsInAtm: decimal.RequireFromString("0.6")}}

	feed, err := NewFeed(primary, fallback)
	if err != nil {
		t.Fatalf("NewFeed失败: %v", err)
	}

	price, name, err := feed.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("GetPrice失败: %v", err)
	}
	if name != "ave" {
		t.Errorf("命中源 = %s, want ave (主源成功不应该继续跑兜底源)", name)
	}
	if !price.DtsInAtm.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("DtsInAtm = %s, want 0.5", price.DtsInAtm)
	}
}

func TestFeed_PrimaryFailsFallbackSucceeds(t *testing.T) {
	primary := stubSource{name: "ave", err: errors.New("接口超时")}
	fallback := stubSource{name: "onchain", price: Price{DtsInAtm: decimal.RequireFromString("0.6")}}

	feed, err := NewFeed(primary, fallback)
	if err != nil {
		t.Fatalf("NewFeed失败: %v", err)
	}

	price, name, err := feed.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("GetPrice失败: %v", err)
	}
	if name != "onchain" {
		t.Errorf("命中源 = %s, want onchain (应该降级到兜底源)", name)
	}
	if !price.DtsInAtm.Equal(decimal.RequireFromString("0.6")) {
		t.Errorf("DtsInAtm = %s, want 0.6", price.DtsInAtm)
	}
}

func TestFeed_AllSourcesFail(t *testing.T) {
	primary := stubSource{name: "ave", err: errors.New("接口超时")}
	fallback := stubSource{name: "onchain", err: errors.New("rpc不可用")}

	feed, err := NewFeed(primary, fallback)
	if err != nil {
		t.Fatalf("NewFeed失败: %v", err)
	}

	_, _, err = feed.GetPrice(context.Background())
	if err == nil {
		t.Fatal("全部源失败时应该返回错误,实际未报错")
	}
	msg := err.Error()
	if !contains(msg, "接口超时") || !contains(msg, "rpc不可用") {
		t.Errorf("错误信息应该包含所有源各自的失败原因,实际: %s", msg)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (func() bool {
		for i := 0; i+len(substr) <= len(s); i++ {
			if s[i:i+len(substr)] == substr {
				return true
			}
		}
		return false
	})()
}
