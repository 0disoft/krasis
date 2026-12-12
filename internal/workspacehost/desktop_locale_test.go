//go:build (windows || linux) && desktop

package workspacehost

import (
	"strings"
	"testing"
)

func TestTrayLocaleIsSingleLanguageAndRejectsUntrustedLabels(t *testing.T) {
	for _, locale := range []string{"ko", "en", "zh-Hans", "hi", "es", "fr"} {
		labels, ok := desktopLocales[locale]
		if !ok {
			t.Fatal(locale)
		}
		for _, label := range []string{labels.open, labels.disconnect, labels.probe, labels.quit, labels.shelf, labels.file, labels.files, labels.received, labels.destination, labels.folder, labels.probeError, labels.pending} {
			if label == "" || strings.Contains(label, "/") {
				t.Fatal("missing or bilingual menu item", label)
			}
		}
	}
	s := &WorkspaceService{updateTrayLabels: func(desktopLabels) { t.Fatal("invalid locale reached native menu") }}
	for _, locale := range []string{"", "ko-KR", "ko / en", "private menu label"} {
		if s.SetTrayLocale(locale) {
			t.Fatal("unsupported locale accepted", locale)
		}
	}
}
