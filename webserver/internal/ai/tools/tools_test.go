package tools

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/llm"
)

// TestRegistryConcurrentAccess 验证注册表在并发注册/移除/读取/合并下安全，
// 配合 go test -race 使用，覆盖外部 MCP 后台对账与对话运行同时读写的场景。
func TestRegistryConcurrentAccess(t *testing.T) {
	shared := NewRegistry()
	handler := func(context.Context, json.RawMessage) (string, []llm.Image, error) {
		return "ok", nil, nil
	}
	var wg sync.WaitGroup
	// 写者：动态增删工具（模拟 MCPClientManager.Reload）。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			name := "mcp__demo__tool"
			shared.Register(Spec{Name: name, Kind: KindRead, Risk: RiskReadonly, External: true}, handler)
			if i%3 == 0 {
				shared.Remove(name)
			}
		}
	}()
	// 读者：合并快照、列举、调用（模拟对话与无人值守运行）。
	for r := 0; r < 3; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				local := NewRegistry()
				local.MergeFrom(shared)
				_ = local.Specs()
				_, _ = local.Get("mcp__demo__tool")
				_, _, _, _ = local.Call(context.Background(), "mcp__demo__tool", json.RawMessage(`{}`))
			}
		}()
	}
	wg.Wait()
}
