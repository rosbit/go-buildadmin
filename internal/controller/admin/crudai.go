package admin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/sysconfig"
)

// CRUD 生成器的 AI 辅助建表端点，复刻 PHP app/admin/library/crud/AIChat.php
// + Crud::aiConfig/aiStream。system prompt 与解析都在前端（web/src/views/backend/crud/ai.ts），
// 后端只做配置透出与上游 SSE 代理。
//
// 注意 start.vue 无条件挂载 <AIDialog>，ai.vue 顶层裸调 getData()→aiConfig，
// 因此 aiConfig 必须存在（哪怕未配置），否则进入 CRUD 页即弹兜底 404。

// CrudAIConfig GET /admin/crud.Crud/aiConfig。
// 返回 {configured, model_list, default_model}；权限同 generate（PHP 手工 check crud/crud/generate）。
func CrudAIConfig(c *xf.Context) error {
	if !hasGeneratePerm(c) {
		return response.FailCode(c, 401, "You have no permission", nil)
	}
	url := strings.TrimSpace(sysconfig.Get("ai_api_url", ""))
	key := sysconfig.Get("ai_api_key", "")
	models := parseAIModelList(sysconfig.Get("ai_model_list", ""))
	return response.Success(c, map[string]interface{}{
		"configured":    url != "" && key != "" && len(models) > 0,
		"model_list":    models,
		"default_model": sysconfig.Get("ai_default_model", ""),
	})
}

// CrudAIStream POST /admin/crud.Crud/aiStream。
// 校验 model 白名单与 messages 后，向上游（OpenAI Responses 兼容）发 stream 请求，
// 原样透传 SSE；上游错误/校验失败按 PHP StreamResponse::error 输出
// `event: error\ndata: {"message":...}\n\n`（HTTP 200）。
func CrudAIStream(c *xf.Context) error {
	if !hasGeneratePerm(c) {
		return sseError(c, "You have no permission")
	}
	var p struct {
		Model       string          `json:"model"`
		Messages    []aiChatMessage `json:"messages"`
		Temperature *float64        `json:"temperature"`
		TopP        *float64        `json:"top_p"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return sseError(c, "Parameter error")
	}

	url := strings.TrimSpace(sysconfig.Get("ai_api_url", ""))
	key := sysconfig.Get("ai_api_key", "")
	if url == "" {
		return sseError(c, "AI API URL is not configured")
	}
	if key == "" {
		return sseError(c, "AI API Key is not configured")
	}
	models := parseAIModelList(sysconfig.Get("ai_model_list", ""))
	okModel := false
	for _, m := range models {
		if m["value"] == p.Model {
			okModel = true
			break
		}
	}
	if p.Model == "" || !okModel {
		return sseError(c, "AI model is not configured")
	}
	input, err := normalizeAIMessages(p.Messages)
	if err != nil {
		return sseError(c, err.Error())
	}
	temp := 0.3
	if p.Temperature != nil {
		temp = *p.Temperature
	}
	topP := 1.0
	if p.TopP != nil {
		topP = *p.TopP
	}

	payload, _ := json.Marshal(map[string]interface{}{
		"model":       p.Model,
		"input":       input,
		"stream":      true,
		"temperature": temp,
		"top_p":       topP,
	})

	req, _ := http.NewRequest("POST", url, bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Content-Type", "application/json")

	// connect 10s；整体不设超时（长流）。
	client := &http.Client{Timeout: 0, Transport: &http.Transport{
		Dial: (&net.Dialer{Timeout: 10 * time.Second}).Dial,
	}}
	resp, err := client.Do(req)
	if err != nil {
		return sseError(c, "AI API error: "+err.Error())
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return sseError(c, fmt.Sprintf("AI API error %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
	}
	defer resp.Body.Close()

	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-cache")
	c.Set("Connection", "keep-alive")
	c.Set("X-Accel-Buffering", "no")
	// fasthttp 流式透传（-1 = chunked，不预读全 body）。
	return c.SendStream(resp.Body, -1)
}

type aiChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// normalizeAIMessages 复刻 PHP normalizeMessages：role 白名单 + 非空 content。
func normalizeAIMessages(msgs []aiChatMessage) ([]aiChatMessage, error) {
	if len(msgs) == 0 {
		return nil, fmt.Errorf("Parameter error")
	}
	out := make([]aiChatMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.Role != "system" && m.Role != "user" && m.Role != "assistant" {
			return nil, fmt.Errorf("Parameter error")
		}
		if m.Content == "" {
			return nil, fmt.Errorf("Parameter error")
		}
		out = append(out, m)
	}
	return out, nil
}

// parseAIModelList ai_model_list 存的是 [{"key":"..","value":".."}] JSON 串。
func parseAIModelList(raw string) []map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var list []map[string]string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil
	}
	return list
}

// hasGeneratePerm 管理员是否持有 crud/crud/generate 节点（超管天然通过）。
func hasGeneratePerm(c *xf.Context) bool {
	a, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return false
	}
	return auth.Can(a.ID, "crud/crud/generate")
}

// sseError 对齐 PHP StreamResponse::error：HTTP 200 + error 事件帧。
func sseError(c *xf.Context, message string) error {
	payload, _ := json.Marshal(map[string]string{"message": message})
	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-cache")
	return c.SendString("event: error\ndata: " + string(payload) + "\n\n")
}
