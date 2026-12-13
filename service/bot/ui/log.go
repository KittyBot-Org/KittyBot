package ui

import (
	"context"
	"log/slog"
	"runtime"
	"time"

	"github.com/topi314/tint"
)

// logErr logs err with message, attributed to the caller of the exported helper that called it.
func logErr(message string, err error) {
	ctx := context.Background()
	if !slog.Default().Enabled(ctx, slog.LevelError) {
		return
	}
	var pcs [1]uintptr
	// Skip runtime.Callers, logErr and the CreateErr/UpdateErr helper.
	runtime.Callers(3, pcs[:])
	r := slog.NewRecord(time.Now(), slog.LevelError, message, pcs[0])
	r.AddAttrs(tint.Err(err))
	_ = slog.Default().Handler().Handle(ctx, r)
}
