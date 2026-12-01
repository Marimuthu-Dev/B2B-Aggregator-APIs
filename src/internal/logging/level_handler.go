package logging

import (
	"context"
	"io"
	"log/slog"
)

// levelSplitHandler routes slog records below LevelError (Debug/Info/Warn) to infoHandler
// (typically stdout) and records at LevelError or above to errHandler (typically stderr).
// This prevents platforms like Azure WebJobs from tagging Info/Warn log lines as ERR.
type levelSplitHandler struct {
	infoHandler slog.Handler
	errHandler  slog.Handler
}

// NewLevelSplitTextHandler returns an slog.Handler that writes Debug/Info/Warn text logs
// to infoOut and Error+ text logs to errOut.
func NewLevelSplitTextHandler(infoOut, errOut io.Writer, opts *slog.HandlerOptions) slog.Handler {
	return &levelSplitHandler{
		infoHandler: slog.NewTextHandler(infoOut, opts),
		errHandler:  slog.NewTextHandler(errOut, opts),
	}
}

func (h *levelSplitHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if level >= slog.LevelError {
		return h.errHandler.Enabled(ctx, level)
	}
	return h.infoHandler.Enabled(ctx, level)
}

func (h *levelSplitHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		return h.errHandler.Handle(ctx, r)
	}
	return h.infoHandler.Handle(ctx, r)
}

func (h *levelSplitHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &levelSplitHandler{
		infoHandler: h.infoHandler.WithAttrs(attrs),
		errHandler:  h.errHandler.WithAttrs(attrs),
	}
}

func (h *levelSplitHandler) WithGroup(name string) slog.Handler {
	return &levelSplitHandler{
		infoHandler: h.infoHandler.WithGroup(name),
		errHandler:  h.errHandler.WithGroup(name),
	}
}
