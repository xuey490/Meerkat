package k8s

import (
	"context"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/apperr"
)

// stopWorkerKubelet 停止已完成硬件身份核对的 worker，防止删除 Node 后 kubelet 重新注册。
// 仅供 remove 的持久检查点之间调用；依赖 systemd，不回退 SSH、不重试。
// 返回停止/查询错误或非 inactive 状态；失败时不得继续删除 Node 或 reset。
func (s *Service) stopWorkerKubelet(ctx context.Context, target string) error {
	if _, _, err := s.exec(ctx, target, []string{"systemctl", "stop", "kubelet.service"}, false, 45*time.Second); err != nil {
		return err
	}
	out, _, err := s.execOn(ctx, target,
		[]string{"systemctl", "show", "kubelet.service", "--property=ActiveState", "--value"},
		true, false, readTimeout, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "inactive" && strings.TrimSpace(out) != "failed" {
		return apperr.Conflict("kubelet 未停止，禁止删除 Node 后发生重新注册")
	}
	return nil
}
