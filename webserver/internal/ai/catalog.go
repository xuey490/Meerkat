package ai

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/ai/llm"
)

// CatalogCount 单个服务商的模型目录上限（同 Motty 的 2000 上限，防失控响应）。
const CatalogCount = 2000

// TestProviderResult 是连通测试的结果。
type TestProviderResult struct {
	// OK 是否连通（能列出模型即视为连通）。
	OK bool `json:"ok"`
	// Models 列到的模型数量。
	Models int `json:"models"`
	// LatencyMs 模型列表请求耗时（毫秒）。
	LatencyMs int64 `json:"latencyMs"`
	// Error 失败原因（服务商错误体已做密钥清洗）。
	Error string `json:"error,omitempty"`
}

// TestProvider 连通测试：带密钥请求一次模型列表，返回数量与耗时，不落库。
func (s *Service) TestProvider(ctx context.Context, id uint) (*TestProviderResult, error) {
	p, err := s.GetProvider(id)
	if err != nil {
		return nil, err
	}
	if !p.HasKey {
		return nil, errors.New("该服务商还没有配置 API Key")
	}
	client, err := s.Client(ctx, p)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	start := time.Now()
	models, err := client.Models(runCtx)
	latency := time.Since(start).Milliseconds()
	result := &TestProviderResult{LatencyMs: latency}
	if err != nil {
		result.Error = err.Error()
		return result, nil
	}
	result.OK = true
	result.Models = len(models)
	return result, nil
}

// RefreshProviderModels 拉取服务商模型目录并整体替换。
// 合并语义移植自 Motty SaveModelCatalog：保留手动添加行的 manual 标记与用户
// 已有的 enabled/reasoning 配置；目录失效标记与刷新时间一并更新。
func (s *Service) RefreshProviderModels(ctx context.Context, id uint) (int, time.Time, error) {
	p, err := s.GetProvider(id)
	if err != nil {
		return 0, time.Time{}, err
	}
	if !p.HasKey {
		return 0, time.Time{}, errors.New("该服务商还没有配置 API Key")
	}
	client, err := s.Client(ctx, p)
	if err != nil {
		return 0, time.Time{}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	infos, err := client.Models(runCtx)
	if err != nil {
		return 0, time.Time{}, err
	}
	if len(infos) > CatalogCount {
		infos = infos[:CatalogCount]
	}

	refreshedAt := time.Now()
	firstModel := ""
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var err error
		firstModel, err = saveCatalog(tx, p.ID, infos, refreshedAt)
		return err
	})
	if err != nil {
		return 0, time.Time{}, err
	}
	// 首次接入：没有任何默认服务商/模型时，自动把该服务商的第一个模型设为默认
	// （语义同 Motty aiFetchDone 末尾的 SetDefaultModel）。
	if firstModel != "" {
		_ = s.ensureDefaultModel(p.ID, firstModel)
	}
	return len(infos), refreshedAt, nil
}

// ensureDefaultModel 在默认模型为空时把第一个模型设为默认（默认服务商为空或
// 恰为当前服务商时一并补齐）。语义同 Motty aiFetchDone 的 SetDefaultModel。
func (s *Service) ensureDefaultModel(providerID uint, modelName string) error {
	values, err := s.Settings()
	if err != nil {
		return err
	}
	if values[SettingDefaultModel] != "" {
		return nil
	}
	providerIDStr := parseUintToStr(providerID)
	if values[SettingDefaultProvider] != "" && values[SettingDefaultProvider] != providerIDStr {
		return nil
	}
	return s.UpdateSettings(map[string]string{
		SettingDefaultProvider: providerIDStr,
		SettingDefaultModel:    modelName,
	})
}

// parseUintToStr 数字转字符串（settings 存储用）。
func parseUintToStr(v uint) string {
	if v == 0 {
		return ""
	}
	return fmt.Sprintf("%d", v)
}

// saveCatalog 在事务内整体替换服务商模型目录，合并语义移植自 Motty aiFetchDone：
//   - 过滤非对话模型（embedding/rerank/语音/生图，见 classify.go）；
//   - 旧行的 enabled/manual/reasoning 配置按模型名保留；
//   - 目录里消失但「用户已启用」或「手动添加」的行保留（防目录抖动丢配置）；
//   - 首次接入（无旧行）时只启用第一个模型；
//   - 返回排序后的第一个模型名（自动设默认用）。
func saveCatalog(tx *gorm.DB, providerID uint, infos []llm.ModelInfo, refreshedAt time.Time) (string, error) {
	// 旧行的用户配置按模型名保留。
	type oldState struct {
		enabled   bool
		manual    bool
		levels    string
		def       string
		rDisabled bool
	}
	old := map[string]oldState{}
	hadExisting := false
	var rows []Model
	if err := tx.Where("provider_id = ?", providerID).Find(&rows).Error; err != nil {
		return "", err
	}
	hadExisting = len(rows) > 0
	for _, r := range rows {
		old[r.Name] = oldState{enabled: r.Enabled, manual: r.Manual,
			levels: r.ReasoningLevels, def: r.ReasoningDefault, rDisabled: r.ReasoningDisabled}
	}
	if err := tx.Where("provider_id = ?", providerID).Delete(&Model{}).Error; err != nil {
		return "", err
	}
	seen := map[string]bool{}
	merged := make([]Model, 0, len(infos))
	for _, info := range infos {
		name := strings.TrimSpace(info.ID)
		if name == "" || seen[name] || !IsChatOrReasoningModel(name) {
			continue
		}
		seen[name] = true
		row := Model{
			ProviderID:  providerID,
			Name:        name,
			DisplayName: strings.TrimSpace(info.DisplayName),
			Enabled:     false, // 新发现的模型默认不启用（保留用户的显式选择）
		}
		if prev, ok := old[name]; ok {
			row.Enabled = prev.enabled
			row.Manual = prev.manual
			row.ReasoningLevels = prev.levels
			row.ReasoningDefault = prev.def
			row.ReasoningDisabled = prev.rDisabled
		}
		merged = append(merged, row)
		if len(merged) >= CatalogCount {
			break
		}
	}
	// 目录里消失、但用户启用过或手动添加的行：保留（同 Motty 的 keep 规则）。
	for name, prev := range old {
		if seen[name] || !(prev.manual || prev.enabled) {
			continue
		}
		merged = append(merged, Model{
			ProviderID:        providerID,
			Name:              name,
			DisplayName:       name,
			Enabled:           prev.enabled,
			Manual:            prev.manual,
			ReasoningLevels:   prev.levels,
			ReasoningDefault:  prev.def,
			ReasoningDisabled: prev.rDisabled,
		})
		seen[name] = true
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Name < merged[j].Name })
	first := ""
	for i := range merged {
		// 首次接入：第一个模型默认启用（否则新服务商一个可用模型都没有）。
		if !hadExisting && i == 0 {
			merged[i].Enabled = true
		}
		if first == "" {
			first = merged[i].Name
		}
		if err := tx.Create(&merged[i]).Error; err != nil {
			return "", err
		}
	}
	if err := tx.Model(&Provider{}).Where("id = ?", providerID).Updates(map[string]any{
		"models_refreshed_at": refreshedAt,
		"models_invalidated":  false,
	}).Error; err != nil {
		return "", err
	}
	return first, nil
}

// ListModels 返回服务商的模型目录（按名称排序）。
func (s *Service) ListModels(providerID uint) ([]Model, error) {
	var rows []Model
	err := s.db.Where("provider_id = ?", providerID).Order("name ASC").Find(&rows).Error
	return rows, err
}

// AddManualModel 手动添加一个模型（重复添加报错）。
func (s *Service) AddManualModel(providerID uint, name, displayName string) (*Model, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("模型名称不能为空")
	}
	var count int64
	if err := s.db.Model(&Model{}).Where("provider_id = ? AND name = ?", providerID, name).
		Count(&count).Error; err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, errors.New("该模型已存在")
	}
	if displayName == "" {
		displayName = name
	}
	row := Model{ProviderID: providerID, Name: name, DisplayName: displayName, Enabled: true, Manual: true}
	if err := s.db.Create(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// UpdateModel 更新模型的启用状态与推理配置。
func (s *Service) UpdateModel(providerID uint, name string, form *Model) error {
	var row Model
	if err := s.db.Where("provider_id = ? AND name = ?", providerID, name).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	row.Enabled = form.Enabled
	row.ReasoningDisabled = form.ReasoningDisabled
	row.ReasoningLevels = strings.TrimSpace(form.ReasoningLevels)
	row.ReasoningDefault = strings.TrimSpace(form.ReasoningDefault)
	return s.db.Save(&row).Error
}

// DeleteManualModel 删除手动添加的模型（目录行不允许手动删）。
func (s *Service) DeleteManualModel(providerID uint, name string) error {
	result := s.db.Where("provider_id = ? AND name = ? AND manual = ?", providerID, name, true).
		Delete(&Model{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("只有手动添加的模型可以删除")
	}
	return nil
}

// EnabledChatModels 返回全部启用服务商下的启用模型（助手模型选择器数据源）。
// 默认模型排最前，其余按服务商名+模型名排序。
func (s *Service) EnabledChatModels() ([]Provider, []Model, error) {
	var providers []Provider
	if err := s.db.Where("enabled = ?", true).Order("name ASC").Find(&providers).Error; err != nil {
		return nil, nil, err
	}
	byID := map[uint]Provider{}
	for _, p := range providers {
		byID[p.ID] = p
	}
	var models []Model
	if len(providers) > 0 {
		ids := make([]uint, 0, len(providers))
		for _, p := range providers {
			ids = append(ids, p.ID)
		}
		if err := s.db.Where("provider_id IN ? AND enabled = ?", ids, true).
			Find(&models).Error; err != nil {
			return nil, nil, err
		}
	}
	sort.Slice(models, func(i, j int) bool {
		pi, pj := byID[models[i].ProviderID], byID[models[j].ProviderID]
		if pi.Name != pj.Name {
			return pi.Name < pj.Name
		}
		return models[i].Name < models[j].Name
	})
	return providers, models, nil
}
