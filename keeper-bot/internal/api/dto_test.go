package api

import (
	"testing"

	"dts-atm-keeper/internal/strategy"
)

func validConfigDTO() configDTO {
	return newConfigDTO(defaultConfig())
}

// TestNewConfigDTO_IncludesTradingWindows 覆盖 newConfigDTO 里 TradingWindows
// 的遍历转换分支——defaultConfig 本身不带交易时间窗口,这里单独构造一个带的。
func TestNewConfigDTO_IncludesTradingWindows(t *testing.T) {
	cfg := defaultConfig()
	cfg.TradingWindows = []strategy.TimeSegment{{StartMinute: 480, EndMinute: 1200}}
	dto := newConfigDTO(cfg)
	if len(dto.TradingWindows) != 1 || dto.TradingWindows[0].StartMinute != 480 || dto.TradingWindows[0].EndMinute != 1200 {
		t.Errorf("TradingWindows 转换不对: %+v", dto.TradingWindows)
	}
}


func TestConfigDTO_ToConfig_HappyPath(t *testing.T) {
	dto := validConfigDTO()
	dto.TradingWindows = []timeSegmentDTO{{StartMinute: 480, EndMinute: 1200}}
	cfg, err := dto.toConfig()
	if err != nil {
		t.Fatalf("合法配置不应报错: %v", err)
	}
	if len(cfg.TradingWindows) != 1 || cfg.TradingWindows[0].StartMinute != 480 || cfg.TradingWindows[0].EndMinute != 1200 {
		t.Errorf("TradingWindows 转换不对: %+v", cfg.TradingWindows)
	}
}

// TestConfigDTO_ToConfig_RejectsInvalid 逐项覆盖 toConfig 的每一处输入校验分支
// (CLAUDE.md 3.3:输入验证在系统边界做,边界上的每条校验规则都该有对应用例)。
func TestConfigDTO_ToConfig_RejectsInvalid(t *testing.T) {
	cases := []struct {
		name   string
		modify func(*configDTO)
	}{
		{"非法sizingMode", func(d *configDTO) { d.SizingMode = "乱填的模式" }},
		{"非法priceMode", func(d *configDTO) { d.PriceMode = "乱填的模式" }},
		{"tickIntervalMin太短", func(d *configDTO) { d.TickIntervalMinSeconds = 5 }},
		{"tickIntervalMax小于min", func(d *configDTO) { d.TickIntervalMaxSeconds = 30 }}, // min默认60
		{"upPctMin不是数字", func(d *configDTO) { d.UpPctMin = "abc" }},
		{"upPctMax超过1", func(d *configDTO) { d.UpPctMax = "1.5" }},
		{"upPctMin为负", func(d *configDTO) { d.UpPctMin = "-0.1" }},
		{"upPctMax小于min", func(d *configDTO) { d.UpPctMax = "0.01" }}, // min默认0.045
		{"downPctMin不是数字", func(d *configDTO) { d.DownPctMin = "abc" }},
		{"downPctMax小于min", func(d *configDTO) { d.DownPctMax = "0.01" }}, // min默认0.045
		{"tickUnitPct不是数字", func(d *configDTO) { d.TickUnitPct = "abc" }},
		{"hops为0", func(d *configDTO) { d.Hops = 0 }},
		{"hops为负", func(d *configDTO) { d.Hops = -1 }},
		{"minAmount不是数字", func(d *configDTO) { d.MinAmount = "abc" }},
		{"minAmount为负", func(d *configDTO) { d.MinAmount = "-1" }},
		{"maxAmount不是数字", func(d *configDTO) { d.MaxAmount = "abc" }},
		{"maxAmount小于minAmount", func(d *configDTO) { d.MaxAmount = "1" }}, // minAmount默认100
		{"maxSlippageBps为负", func(d *configDTO) { d.MaxSlippageBps = -1 }},
		{"maxSlippageBps超过上限", func(d *configDTO) { d.MaxSlippageBps = 10_001 }},
		{"tradingWindows分钟为负", func(d *configDTO) {
			d.TradingWindows = []timeSegmentDTO{{StartMinute: -1, EndMinute: 100}}
		}},
		{"tradingWindows分钟超过1440", func(d *configDTO) {
			d.TradingWindows = []timeSegmentDTO{{StartMinute: 0, EndMinute: 1440}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dto := validConfigDTO()
			c.modify(&dto)
			if _, err := dto.toConfig(); err == nil {
				t.Errorf("%s: 期望报错,实际没报错", c.name)
			}
		})
	}
}
