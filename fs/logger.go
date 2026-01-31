package fs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
)

// ANSI color codes
const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorBlue   = "\033[34m"
	colorCyan   = "\033[36m"
)

const maxPathLen = 40 // truncate paths longer than this

type Logger struct{}

func NewLogger() *Logger {
	return &Logger{}
}

// Log prints a colored, aligned, truncated log to stdout
func (l *Logger) Log(ctx context.Context, action, path string, extra any) {
	pid := fuseCtxPid(ctx)
	timestamp := time.Now().Format("15:04:05") // HH:MM:SS for compactness
	color := pickColor(action)
	truncatedPath := truncatePath(path, maxPathLen)

	// Align columns: [TIME] PID  ACTION     PATH  EXTRA
	fmt.Printf("%s[%s] (%4d) %-8s %-*s %+v%s\n", color, timestamp, pid, action, maxPathLen, truncatedPath, extra, colorReset)
}

// pickColor selects a color for the action
func pickColor(action string) string {
	switch strings.ToUpper(action) {
	case "READ", "OPEN":
		return colorGreen
	case "WRITE", "CREATE":
		return colorYellow
	case "DELETE", "REMOVE":
		return colorRed
	default:
		return colorCyan
	}
}

// truncatePath shortens a path with ellipsis if too long
func truncatePath(path string, maxLen int) string {
	if len(path) <= maxLen {
		return path
	}
	return "…" + path[len(path)-maxLen+1:]
}

// fuseCtxPid extracts PID from FUSE context
func fuseCtxPid(ctx context.Context) uint32 {
	c, ok := fuse.FromContext(ctx)
	if !ok {
		return 0
	}
	return c.Pid
}
