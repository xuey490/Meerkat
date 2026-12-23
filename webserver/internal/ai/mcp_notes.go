package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

// registerMCPNoteTools 注册对齐 Motty 的笔记工具（note_query / note_edit）。
func registerMCPNoteTools(registry *tools.Registry, orch *chatOrchestrator) {
	registry.Register(tools.Spec{
		Name: "note_query", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "查询平台 AI 笔记库。action: search 返回笔记摘要与版本；read 读取正文（按 Unicode 字符分页，需带 expected_version 校验）；tags / folders 列出标签与文件夹；hosts / host_groups 列出可关联的纳管主机与分组。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["search","read","tags","folders","hosts","host_groups"]},` +
			`"id":{"type":"string"},` +
			`"query":{"type":"string"},` +
			`"offset":{"type":"integer","minimum":0},` +
			`"limit":{"type":"integer","minimum":1,"maximum":50},` +
			`"expected_version":{"type":"integer","minimum":1},` +
			`"max_chars":{"type":"integer","minimum":1,"maximum":4096}` +
			`},"required":["action"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return orch.svc.handleNoteQuery(ctx, args)
	})

	registry.Register(tools.Spec{
		Name: "note_edit", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "编辑平台 AI 笔记库。create 需要 title 与 body；update 需要 id 与 version 并只改动给出的字段；replace 需要 id、version、old_text、new_text 且 old_text 必须唯一匹配；folder_create / folder_update / folder_delete 管理文件夹。写前请先 note_query read 并携带最新版本号。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["create","update","replace","folder_create","folder_update","folder_delete"]},` +
			`"id":{"type":"string"},` +
			`"version":{"type":"integer","minimum":1},` +
			`"title":{"type":"string"},` +
			`"body":{"type":"string"},` +
			`"tags":{"type":"array","items":{"type":"string"}},` +
			`"folder":{"type":"string"},` +
			`"host_ids":{"type":"array","items":{"type":"string"}},` +
			`"old_text":{"type":"string"},` +
			`"new_text":{"type":"string"},` +
			`"name":{"type":"string"},` +
			`"new_name":{"type":"string"},` +
			`"parent":{"type":"string"}` +
			`},"required":["action"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return orch.svc.handleNoteEdit(ctx, args)
	})

	// remember 对齐 OpsMini：把一条稳定事实写入笔记库，风险按只读计（只动 Agent 自己的备忘）。
	registry.Register(tools.Spec{
		Name: "remember", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Remember a stable fact about a host or service for later sessions. Do not store secrets, guesses or transient metrics.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"subject":{"type":"string","description":"Service, path, host or component name."},` +
			`"fact":{"type":"string","description":"One stable fact to keep."}` +
			`},"required":["subject","fact"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		subject := strings.TrimSpace(tools.Arg(args, "subject"))
		fact := strings.TrimSpace(tools.Arg(args, "fact"))
		if subject == "" || fact == "" {
			return "", nil, fmt.Errorf("subject 与 fact 不能为空")
		}
		payload, _ := json.Marshal(map[string]any{
			"action": "create", "title": subject, "body": fact, "tags": []string{"remember"},
		})
		return orch.svc.handleNoteEdit(ctx, payload)
	})
}

// noteTagsOf 解析笔记标签 JSON。
func noteTagsOf(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// noteHostIDsOf 解析笔记关联主机 JSON。
func noteHostIDsOf(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// encodeStringList 把字符串列表编码为 JSON 数组文本。
func encodeStringList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(items)
	return string(b)
}

// handleNoteQuery 执行 note_query 工具。
func (s *Service) handleNoteQuery(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
	if s.db == nil {
		return "", nil, errors.New("笔记库不可用")
	}
	action := tools.Arg(args, "action")
	switch action {
	case "search":
		query := strings.ToLower(strings.TrimSpace(tools.Arg(args, "query")))
		offset := tools.ArgInt(args, "offset", 0)
		if offset < 0 {
			offset = 0
		}
		limit := tools.ArgInt(args, "limit", 10)
		if limit < 1 || limit > 50 {
			limit = 10
		}
		var rows []AINote
		if err := s.db.Order("update_time DESC").Find(&rows).Error; err != nil {
			return "", nil, err
		}
		filtered := make([]AINote, 0, len(rows))
		for _, row := range rows {
			if query == "" || strings.Contains(strings.ToLower(row.Title), query) ||
				strings.Contains(strings.ToLower(row.Body), query) ||
				strings.Contains(strings.ToLower(row.Tags), query) {
				filtered = append(filtered, row)
			}
		}
		total := len(filtered)
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}
		list := make([]map[string]any, 0, end-offset)
		for _, row := range filtered[offset:end] {
			summary := []rune(row.Body)
			if len(summary) > 240 {
				summary = summary[:240]
			}
			list = append(list, map[string]any{
				"id": row.ID, "title": row.Title, "version": row.Version,
				"tags": noteTagsOf(row.Tags), "folder": row.Folder,
				"host_ids": noteHostIDsOf(row.HostIDs),
				"summary":  string(summary), "updated_at": row.UpdatedAt.Format(time.RFC3339),
			})
		}
		var next any
		if end < total {
			next = end
		}
		return mustJSON(map[string]any{"notes": list, "total": total, "next_offset": next})
	case "read":
		id := strings.TrimSpace(tools.Arg(args, "id"))
		if id == "" {
			return "", nil, errors.New("read 需要 id")
		}
		var row AINote
		if err := s.db.First(&row, "id = ?", id).Error; err != nil {
			return "", nil, fmt.Errorf("笔记不存在: %s", id)
		}
		if expected := tools.ArgInt(args, "expected_version", 0); expected > 0 && expected != row.Version {
			return "", nil, fmt.Errorf("version_conflict：笔记当前版本为 %d", row.Version)
		}
		offset := tools.ArgInt(args, "offset", 0)
		if offset < 0 {
			offset = 0
		}
		maxChars := tools.ArgInt(args, "max_chars", 4096)
		if maxChars < 1 || maxChars > 4096 {
			maxChars = 4096
		}
		runes := []rune(row.Body)
		if offset > len(runes) {
			offset = len(runes)
		}
		end := offset + maxChars
		if end > len(runes) {
			end = len(runes)
		}
		var next any
		if end < len(runes) {
			next = end
		}
		return mustJSON(map[string]any{
			"id": row.ID, "title": row.Title, "version": row.Version,
			"tags": noteTagsOf(row.Tags), "folder": row.Folder,
			"host_ids": noteHostIDsOf(row.HostIDs),
			"body":     string(runes[offset:end]), "offset": offset,
			"next_offset": next, "body_complete": end >= len(runes),
		})
	case "tags":
		var rows []AINote
		if err := s.db.Find(&rows).Error; err != nil {
			return "", nil, err
		}
		set := map[string]bool{}
		for _, row := range rows {
			for _, tag := range noteTagsOf(row.Tags) {
				if tag = strings.TrimSpace(tag); tag != "" {
					set[tag] = true
				}
			}
		}
		tags := make([]string, 0, len(set))
		for tag := range set {
			tags = append(tags, tag)
		}
		sort.Strings(tags)
		return mustJSON(map[string]any{"tags": tags})
	case "folders":
		var folders []AINoteFolder
		if err := s.db.Order("name ASC").Find(&folders).Error; err != nil {
			return "", nil, err
		}
		var rows []AINote
		if err := s.db.Find(&rows).Error; err != nil {
			return "", nil, err
		}
		set := map[string]bool{}
		for _, f := range folders {
			set[f.Name] = true
		}
		for _, row := range rows {
			if row.Folder != "" {
				set[row.Folder] = true
			}
		}
		names := make([]string, 0, len(set))
		for name := range set {
			names = append(names, name)
		}
		sort.Strings(names)
		return mustJSON(map[string]any{"folders": names})
	case "hosts":
		if s.chat == nil || s.chat.deps.Monitor == nil {
			return "", nil, errors.New("监控查询服务不可用")
		}
		page, err := s.chat.deps.Monitor.Agents(1, 500, "", "")
		if err != nil {
			return "", nil, err
		}
		scope, scoped := mcpHostScopeFromContext(ctx)
		out := []map[string]any{}
		for _, a := range page.List {
			if scoped && !scope.Allows(a.ID) {
				continue
			}
			out = append(out, map[string]any{"id": a.ID, "name": a.Hostname, "address": a.CurrentIP, "group": a.Site})
		}
		return mustJSON(map[string]any{"hosts": out})
	case "host_groups":
		if s.chat == nil || s.chat.deps.Monitor == nil {
			return "", nil, errors.New("监控查询服务不可用")
		}
		page, err := s.chat.deps.Monitor.Agents(1, 500, "", "")
		if err != nil {
			return "", nil, err
		}
		set := map[string]bool{}
		for _, a := range page.List {
			parts := []string{}
			if strings.TrimSpace(a.Site) != "" {
				parts = append(parts, a.Site)
			}
			if strings.TrimSpace(a.Role) != "" {
				parts = append(parts, a.Role)
			}
			if len(parts) > 0 {
				set[strings.Join(parts, "/")] = true
			}
		}
		groups := make([]string, 0, len(set))
		for g := range set {
			groups = append(groups, g)
		}
		sort.Strings(groups)
		return mustJSON(map[string]any{"host_groups": groups})
	default:
		return "", nil, fmt.Errorf("未知 note_query action: %s", action)
	}
}

// handleNoteEdit 执行 note_edit 工具。
func (s *Service) handleNoteEdit(_ context.Context, args json.RawMessage) (string, []llm.Image, error) {
	if s.db == nil {
		return "", nil, errors.New("笔记库不可用")
	}
	action := tools.Arg(args, "action")
	now := time.Now()
	switch action {
	case "create":
		title := strings.TrimSpace(tools.Arg(args, "title"))
		body := tools.Arg(args, "body")
		if title == "" || body == "" {
			return "", nil, errors.New("create 需要 title 与 body")
		}
		row := &AINote{
			ID:        newMCPID("note_"),
			Title:     title,
			Body:      body,
			Tags:      encodeStringList(tools.ArgStringSlice(args, "tags")),
			Folder:    strings.TrimSpace(tools.Arg(args, "folder")),
			HostIDs:   encodeStringList(tools.ArgStringSlice(args, "host_ids")),
			Version:   1,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.db.Create(row).Error; err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"id": row.ID, "version": row.Version})
	case "update", "replace":
		id := strings.TrimSpace(tools.Arg(args, "id"))
		version := tools.ArgInt(args, "version", 0)
		if id == "" || version <= 0 {
			return "", nil, errors.New(action + " 需要 id 与 version")
		}
		var row AINote
		if err := s.db.First(&row, "id = ?", id).Error; err != nil {
			return "", nil, fmt.Errorf("笔记不存在: %s", id)
		}
		if row.Version != version {
			return "", nil, fmt.Errorf("version_conflict：笔记当前版本为 %d", row.Version)
		}
		if action == "replace" {
			oldText := tools.Arg(args, "old_text")
			newText := tools.Arg(args, "new_text")
			if oldText == "" {
				return "", nil, errors.New("replace 需要非空 old_text")
			}
			if count := strings.Count(row.Body, oldText); count != 1 {
				return "", nil, fmt.Errorf("old_text 必须唯一匹配，当前匹配 %d 次", count)
			}
			row.Body = strings.Replace(row.Body, oldText, newText, 1)
		} else {
			if title := strings.TrimSpace(tools.Arg(args, "title")); title != "" {
				row.Title = title
			}
			if hasArg(args, "body") {
				row.Body = tools.Arg(args, "body")
			}
			if hasArg(args, "tags") {
				row.Tags = encodeStringList(tools.ArgStringSlice(args, "tags"))
			}
			if hasArg(args, "folder") {
				row.Folder = strings.TrimSpace(tools.Arg(args, "folder"))
			}
			if hasArg(args, "host_ids") {
				row.HostIDs = encodeStringList(tools.ArgStringSlice(args, "host_ids"))
			}
		}
		row.Version++
		row.UpdatedAt = now
		result := s.db.Model(&AINote{}).Where("id = ? AND version = ?", id, version).
			Updates(map[string]any{
				"title": row.Title, "body": row.Body, "tags": row.Tags,
				"folder": row.Folder, "host_ids": row.HostIDs,
				"version": row.Version, "update_time": now,
			})
		if result.Error != nil {
			return "", nil, result.Error
		}
		if result.RowsAffected == 0 {
			return "", nil, errors.New("version_conflict：笔记已被其他操作修改，请重新读取")
		}
		return mustJSON(map[string]any{"id": row.ID, "version": row.Version})
	case "folder_create":
		name := strings.TrimSpace(tools.Arg(args, "name"))
		if name == "" {
			return "", nil, errors.New("folder_create 需要 name")
		}
		if err := s.db.FirstOrCreate(&AINoteFolder{Name: name, CreatedAt: now}, AINoteFolder{Name: name}).Error; err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"folder": name})
	case "folder_update":
		name := strings.TrimSpace(tools.Arg(args, "name"))
		newName := strings.TrimSpace(tools.Arg(args, "new_name"))
		if name == "" || newName == "" {
			return "", nil, errors.New("folder_update 需要 name 与 new_name")
		}
		if err := s.db.Model(&AINoteFolder{}).Where("name = ?", name).Update("name", newName).Error; err != nil {
			return "", nil, err
		}
		if err := s.db.Model(&AINote{}).Where("folder = ?", name).Update("folder", newName).Error; err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"folder": newName})
	case "folder_delete":
		name := strings.TrimSpace(tools.Arg(args, "name"))
		if name == "" {
			return "", nil, errors.New("folder_delete 需要 name")
		}
		var count int64
		if err := s.db.Model(&AINote{}).Where("folder = ?", name).Count(&count).Error; err != nil {
			return "", nil, err
		}
		if count > 0 {
			return "", nil, fmt.Errorf("文件夹非空（%d 篇笔记），不能删除", count)
		}
		if err := s.db.Where("name = ?", name).Delete(&AINoteFolder{}).Error; err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"deleted": name})
	default:
		return "", nil, fmt.Errorf("未知 note_edit action: %s", action)
	}
}

// hasArg 判断原始参数 JSON 中是否存在指定键。
func hasArg(args json.RawMessage, key string) bool {
	return tools.HasJSONKey(args, key)
}

// mustJSON 把结果序列化为 JSON 字符串。
func mustJSON(v any) (string, []llm.Image, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", nil, err
	}
	return string(b), nil, nil
}
