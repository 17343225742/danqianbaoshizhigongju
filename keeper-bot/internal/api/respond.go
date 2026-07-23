package api

import (
	"encoding/json"
	"log"
	"net/http"
)

// writeJSON 把 v 序列化成 JSON 写回,统一设置 Content-Type。序列化失败只可能是
// 编程错误(传了不可序列化的类型),记日志即可——此时响应头可能已经发出,没法
// 再改状态码。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: 写JSON响应失败: %v", err)
	}
}

// writeError 用统一的 {"error": "..."} 结构返回错误。错误文案面向前端展示,
// 保持人类可读、不泄露内部堆栈/实现细节。
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}
