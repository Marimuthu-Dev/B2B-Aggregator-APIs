package logging

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestLevelSplitTextHandler(t *testing.T) {
	var infoBuf, errBuf bytes.Buffer
	h := NewLevelSplitTextHandler(&infoBuf, &errBuf, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(h).With(slog.String("worker", "fitness")).WithGroup("batch")

	logger.Info("fitness worker batch: no pending leads", slog.Int("leadCount", 0))
	logger.Warn("transient warning", slog.Int("attempt", 1))
	logger.Error("fitness cert lead failed", slog.Int64("leadID", 116))

	infoOut := infoBuf.String()
	errOut := errBuf.String()

	if !strings.Contains(infoOut, "fitness worker batch: no pending leads") {
		t.Fatalf("expected INFO message on infoOut, got %q", infoOut)
	}
	if !strings.Contains(infoOut, "transient warning") {
		t.Fatalf("expected WARN message on infoOut, got %q", infoOut)
	}
	if strings.Contains(infoOut, "fitness cert lead failed") {
		t.Fatalf("did not expect ERROR message on infoOut, got %q", infoOut)
	}

	if !strings.Contains(errOut, "fitness cert lead failed") {
		t.Fatalf("expected ERROR message on errOut, got %q", errOut)
	}
	if strings.Contains(errOut, "fitness worker batch: no pending leads") || strings.Contains(errOut, "transient warning") {
		t.Fatalf("did not expect INFO/WARN message on errOut, got %q", errOut)
	}
	if !strings.Contains(infoOut, "worker=fitness") || !strings.Contains(infoOut, "batch.leadCount=0") {
		t.Fatalf("expected WithAttrs and WithGroup preserved on infoOut, got %q", infoOut)
	}
	if !strings.Contains(errOut, "worker=fitness") || !strings.Contains(errOut, "batch.leadID=116") {
		t.Fatalf("expected WithAttrs and WithGroup preserved on errOut, got %q", errOut)
	}
}
