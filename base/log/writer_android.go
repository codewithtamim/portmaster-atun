//go:build android

package log

/*
#cgo LDFLAGS: -llog
#include <android/log.h>
#include <stdlib.h>
*/
import "C"

import (
	"unsafe"
)

const androidLogTag = "Portmaster"

func init() {
	androidLog = writeAndroidLog
	androidLogRaw = func(text string) { writeAndroidLog(severityOfLine(text), text) }
}

var logcatFilter func(level Severity, text string) (string, bool)

// SetLogcatFilter sets a filter that can change or drop lines before they are
// written to logcat. The in-memory logs are not filtered. Must be called before Start().
func SetLogcatFilter(filter func(level Severity, text string) (string, bool)) {
	logcatFilter = filter
}

func writeAndroidLog(level Severity, text string) {
	// Add to recent logs before filtering, as the debug report needs all lines.
	recentLogs.add(text)

	if logcatFilter != nil {
		var keep bool
		if text, keep = logcatFilter(level, text); !keep {
			return
		}
	}
	var prio C.int
	switch level {
	case TraceLevel, DebugLevel:
		prio = C.ANDROID_LOG_DEBUG
	case WarningLevel:
		prio = C.ANDROID_LOG_WARN
	case ErrorLevel, CriticalLevel:
		prio = C.ANDROID_LOG_ERROR
	case InfoLevel:
		fallthrough
	default:
		prio = C.ANDROID_LOG_INFO
	}

	ctag := C.CString(androidLogTag)
	ctext := C.CString(text)
	C.__android_log_write(prio, ctag, ctext)
	C.free(unsafe.Pointer(ctag))
	C.free(unsafe.Pointer(ctext))
}
