//go:build with_soar

package soar

import (
	"context"
	"log/slog"

	"github.com/sagernet/sing-box/log"
)

type bridgeHandler struct {
	logger log.ContextLogger
	attrs  []slog.Attr
}

func newLibraryLogger(logger log.ContextLogger) *slog.Logger {
	return slog.New(&bridgeHandler{logger: logger})
}

func (h *bridgeHandler) Enabled(context.Context, slog.Level) bool {
	return true
}

func (h *bridgeHandler) Handle(ctx context.Context, record slog.Record) error {
	message := record.Message
	for _, attr := range h.attrs {
		message += " " + attr.Key + "=" + attr.Value.String()
	}
	record.Attrs(func(attr slog.Attr) bool {
		message += " " + attr.Key + "=" + attr.Value.String()
		return true
	})
	switch {
	case record.Level >= slog.LevelWarn:
		h.logger.WarnContext(ctx, message)
	case record.Level >= slog.LevelInfo:
		h.logger.InfoContext(ctx, message)
	default:
		h.logger.DebugContext(ctx, message)
	}
	return nil
}

func (h *bridgeHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	merged := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	merged = append(merged, h.attrs...)
	merged = append(merged, attrs...)
	return &bridgeHandler{logger: h.logger, attrs: merged}
}

func (h *bridgeHandler) WithGroup(string) slog.Handler {
	return h
}
