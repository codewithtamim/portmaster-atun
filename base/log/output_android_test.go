//go:build android && cgo

package log

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/lmittmann/tint"
)

func TestSeverityOfLine(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger := slog.New(tint.NewHandler(&buf, &tint.Options{
		AddSource: true, Level: slog.LevelDebug, TimeFormat: timeFormat, NoColor: true,
	}))
	for level, want := range map[slog.Level]Severity{
		slog.LevelDebug: DebugLevel, slog.LevelInfo: InfoLevel, slog.LevelWarn: WarningLevel,
		slog.LevelError: ErrorLevel, slog.LevelError + 4: ErrorLevel,
	} {
		buf.Reset()
		logger.Log(t.Context(), level, "worker failed")
		if got := severityOfLine(buf.String()); got != want {
			t.Errorf("%q: severity %v, want %v", buf.String(), got, want)
		}
	}
	for _, report := range []string{"===== PANIC =====\nboom", "===== Error Report =====\nboom"} {
		if got := severityOfLine(report); got != ErrorLevel {
			t.Errorf("%q: severity %v, want error", report, got)
		}
	}
}
