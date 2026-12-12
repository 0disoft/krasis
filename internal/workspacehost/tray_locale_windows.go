//go:build windows && desktop

package workspacehost

import "github.com/wailsapp/wails/v3/pkg/application"

func trayMenuLabels(locale string) ([5]string, bool) {
	switch locale {
	case "ko":
		return [5]string{"열기", "연결 해제", "PIN 창 입력 시험", "관리 앱 종료 · 에이전트 유지", "빠른 실행 · 보관함"}, true
	case "en":
		return [5]string{"Open", "Disconnect", "PIN input test", "Quit UI · Keep agent running", "Quick actions · Shelf"}, true
	}
	return [5]string{}, false
}

// Only the supported locale crosses the bridge; menu text and actions remain
// native-owned. The existing UI locale preference is the single source of truth.
func (s *WorkspaceService) SetTrayLocale(locale string) bool {
	labels, ok := trayMenuLabels(locale)
	if !ok || s.updateTrayLabels == nil {
		return false
	}
	application.InvokeSync(func() { s.updateTrayLabels(labels) })
	return true
}
