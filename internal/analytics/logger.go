package analytics

import (
	"context"
	"fmt"
	"io"
	"os"
)

// Logger 是默认埋点组件：暂时只打印原始负载，便于联调观察。
type Logger struct {
	Out io.Writer
}

func NewLogger() *Logger {
	return &Logger{Out: os.Stdout}
}

func (l *Logger) Name() string {
	return "logger"
}

func (l *Logger) Handle(_ context.Context, req Request) error {
	out := l.Out
	if out == nil {
		out = os.Stdout
	}
	_, err := fmt.Fprintf(out, "[analytics] app=%s payload=%s\n", req.AppSlug, req.Payload)
	return err
}
