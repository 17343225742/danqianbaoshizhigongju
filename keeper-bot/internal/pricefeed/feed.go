package pricefeed

import (
	"context"
	"errors"
	"fmt"
)

// Feed 按传入顺序对价格源做优先级降级:排在前面的是主源(计划中未来接入的
// AVE.ai),排在后面的是兜底源(链上直接读池子)。命中即返回,不会因为主源
// 已经成功还继续白跑兜底源的请求。
type Feed struct {
	sources []Source
}

// NewFeed 按优先级从高到低传入价格源,至少要传一个,否则返回错误
// (而不是构造出一个"永远取不到价"的空 Feed,让问题在调用 GetPrice 时才暴露)。
func NewFeed(sources ...Source) (*Feed, error) {
	if len(sources) == 0 {
		return nil, errors.New("pricefeed: 至少需要一个价格源")
	}
	return &Feed{sources: sources}, nil
}

// GetPrice 依次尝试每个价格源,第一个成功的结果直接返回(附带命中的源名称,
// 便于日志/告警区分"正常主源"和"已降级到兜底源")。全部失败时,把每个源
// 各自的失败原因都保留在返回的 error 里,不能只报一句"取价失败"这种
// 没有排查线索的空洞错误。
func (f *Feed) GetPrice(ctx context.Context) (price Price, sourceName string, err error) {
	var errs []error
	for _, s := range f.sources {
		p, e := s.GetPrice(ctx)
		if e == nil {
			return p, s.Name(), nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", s.Name(), e))
	}
	return Price{}, "", fmt.Errorf("pricefeed: 全部价格源均失败: %w", errors.Join(errs...))
}
