package api

import (
	"net/http"
	"strconv"
	"time"
)

// handleGetStats 处理 GET /api/stats:合约原始统计 + owner 地址 + 当天基准锚点。
func (s *Server) handleGetStats(w http.ResponseWriter, r *http.Request) {
	stat, err := s.statsSource.GetStats(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "查询链上统计失败,请稍后重试")
		return
	}
	owner, err := s.statsSource.Owner(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "查询合约owner失败,请稍后重试")
		return
	}

	// 当天基准锚点用于前端"实时价 vs 当天AVE划线价"的并排对比。查询失败不
	// 阻断整个统计响应——基准价展示是锦上添花,链上统计和价格才是核心,基准价
	// 拿不到就当"还没有"处理(anchorOK=false),前端展示"计算中"而不是让整个
	// 面板503不可用。
	priceMode := string(s.control.GetConfig().PriceMode)
	anchor, anchorOK, err := s.baselines.GetTodayBaseline(r.Context())
	if err != nil {
		anchorOK = false
	}
	writeJSON(w, http.StatusOK, newStatsResponse(stat, owner, priceMode, anchor, anchorOK))
}

// defaultExecutionsLimit/maxExecutionsLimit 约束 ?limit= 的取值范围,防止
// 前端传一个天文数字的limit导致一次查询把整张表扫出来。
const (
	defaultExecutionsLimit = 50
	maxExecutionsLimit     = 500
)

// handleListExecutions 处理 GET /api/executions?limit=&offset=。
func (s *Server) handleListExecutions(w http.ResponseWriter, r *http.Request) {
	limit, err := parseIntQuery(r, "limit", defaultExecutionsLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "limit 参数不合法")
		return
	}
	if limit <= 0 || limit > maxExecutionsLimit {
		writeError(w, http.StatusBadRequest, "limit 必须在 1~500 之间")
		return
	}
	offset, err := parseIntQuery(r, "offset", 0)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "offset 参数不合法")
		return
	}

	records, err := s.history.ListExecutions(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "查询执行历史失败,请稍后重试")
		return
	}
	resp := make([]executionResponse, len(records))
	for i, rec := range records {
		resp[i] = newExecutionResponse(rec)
	}
	writeJSON(w, http.StatusOK, resp)
}

// allowedKlinePeriods 限制K线周期只能是这几种预设值,不接受任意秒数——K线图
// 前端只有这几档切换按钮,开放任意值没有实际用处,还要多做一层"防止period
// 传0/负数"这类边界校验,不如直接白名单收紧输入。
var allowedKlinePeriods = map[string]time.Duration{
	"1m":  time.Minute,
	"5m":  5 * time.Minute,
	"15m": 15 * time.Minute,
	"1h":  time.Hour,
	"4h":  4 * time.Hour,
	"1d":  24 * time.Hour,
}

// maxKlineRange 限制单次查询的时间跨度上限,避免 ?from=0&to=<很大的数> 这种
// 请求把全部历史快照一次性查出来聚合,拖慢响应甚至打爆内存。
const maxKlineRange = 90 * 24 * time.Hour

// handleGetKline 处理 GET /api/kline?period=15m&from=<unix秒>&to=<unix秒>。
func (s *Server) handleGetKline(w http.ResponseWriter, r *http.Request) {
	periodStr := r.URL.Query().Get("period")
	if periodStr == "" {
		periodStr = "15m"
	}
	period, ok := allowedKlinePeriods[periodStr]
	if !ok {
		writeError(w, http.StatusBadRequest, "period 必须是 1m/5m/15m/1h/4h/1d 之一")
		return
	}

	now := s.clock()
	to := now
	if v := r.URL.Query().Get("to"); v != "" {
		unix, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "to 参数不合法")
			return
		}
		to = time.Unix(unix, 0).UTC()
	}
	from := to.Add(-24 * time.Hour)
	if v := r.URL.Query().Get("from"); v != "" {
		unix, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "from 参数不合法")
			return
		}
		from = time.Unix(unix, 0).UTC()
	}
	if !to.After(from) {
		writeError(w, http.StatusBadRequest, "to 必须晚于 from")
		return
	}
	if to.Sub(from) > maxKlineRange {
		writeError(w, http.StatusBadRequest, "查询时间跨度超过上限(90天)")
		return
	}

	candles, err := s.history.GetKline(r.Context(), period, from, to)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "查询K线数据失败,请稍后重试")
		return
	}
	resp := make([]candleResponse, len(candles))
	for i, c := range candles {
		resp[i] = newCandleResponse(c)
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleGetConfig 处理 GET /api/config,任何人可读(不含敏感信息,前端展示
// 当前生效参数用)。
func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, newConfigDTO(s.control.GetConfig()))
}

func parseIntQuery(r *http.Request, key string, defaultValue int) (int, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return defaultValue, nil
	}
	return strconv.Atoi(v)
}
