// Package logging configura o slog em JSON no formato que o Cloud Logging entende
// (campos "severity" e "message"), para os logs aparecerem com nível correto no console do Google.
package logging

import (
	"io"
	"log/slog"
	"strings"
)

func Novo(saida io.Writer, nivel string) *slog.Logger {
	var lv slog.Level
	switch strings.ToLower(nivel) {
	case "debug":
		lv = slog.LevelDebug
	case "warn", "aviso":
		lv = slog.LevelWarn
	case "error", "erro":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	h := slog.NewJSONHandler(saida, &slog.HandlerOptions{
		Level: lv,
		ReplaceAttr: func(grupos []string, a slog.Attr) slog.Attr {
			if len(grupos) > 0 {
				return a
			}
			switch a.Key {
			case slog.MessageKey:
				a.Key = "message"
			case slog.LevelKey:
				a.Key = "severity"
				if l, ok := a.Value.Any().(slog.Level); ok && l == slog.LevelWarn {
					a.Value = slog.StringValue("WARNING")
				}
			case slog.TimeKey:
				a.Key = "time"
			}
			return a
		},
	})
	return slog.New(h)
}
