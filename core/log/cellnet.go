package log

import (
	"regexp"
	"runtime"
	"strings"

	"github.com/davyxu/golog"
	"go.uber.org/zap/zapcore"
)

var (
	gologLineRE = regexp.MustCompile(`^\[(DEBU|INFO|WARN|ERRO)\]\s+(?:(\S+)\s+)?(\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(?:\.\d{3})?)\s?(.*)$`)
	ansiRE      = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

// RedirectCellnet routes all currently registered golog loggers (cellnet's
// internal loggers) into the zap pipeline. Call it after Init and after all
// cellnet packages have been imported.
func RedirectCellnet() {
	level := currentLevelName()
	_ = golog.VisitLogger(".*", func(logger *golog.Logger) bool {
		logger.EnableColor(false)
		logger.SetParts(golog.LogPart_Level, golog.LogPart_Name, golog.LogPart_Time)
		logger.SetOutptut(cellnetWriter{})
		logger.SetLevelByString(level)
		return true
	})
}

type cellnetWriter struct{}

func (cellnetWriter) Write(data []byte) (int, error) {
	raw := ansiRE.ReplaceAllString(string(data), "")
	raw = strings.TrimRight(raw, "\r\n")
	if raw == "" {
		return len(data), nil
	}

	pc, file, line, ok := callerOutsideGolog(3)
	for _, text := range strings.Split(raw, "\n") {
		text = strings.TrimRight(text, "\r")
		if text == "" {
			continue
		}
		level, name, message := parseGologLine(text)
		writeEntry(level, name, message, pc, file, line, ok)
	}
	return len(data), nil
}

func parseGologLine(text string) (zapcore.Level, string, string) {
	matches := gologLineRE.FindStringSubmatch(text)
	if len(matches) != 5 {
		return zapcore.InfoLevel, "cellnet", text
	}
	return gologLevel(matches[1]), matches[2], matches[4]
}

func gologLevel(tag string) zapcore.Level {
	switch tag {
	case "DEBU":
		return zapcore.DebugLevel
	case "WARN":
		return zapcore.WarnLevel
	case "ERRO":
		return zapcore.ErrorLevel
	default:
		return zapcore.InfoLevel
	}
}

func callerOutsideGolog(skip int) (uintptr, string, int, bool) {
	pcs := make([]uintptr, 16)
	n := runtime.Callers(skip, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if frame.Function != "" && !strings.Contains(frame.Function, "github.com/davyxu/golog.") {
			return frame.PC, frame.File, frame.Line, true
		}
		if !more {
			break
		}
	}
	return 0, "", 0, false
}
