//go:build !linux && !windows

package perception

import "context"

// startFileWatch 在非 Linux 平台上为空实现（Windows 的实时通道走 ReadDirectoryChangesW，
// 尚未实现；周期扫描仍然生效，只是没有实时性）。
//
// 参数 Parameters:
//   - ctx (context.Context): 生命周期上下文。
func (w *Worker) startFileWatch(ctx context.Context) {}
