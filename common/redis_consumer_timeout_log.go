package common

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
)

// Resolve the service caller only on a deadline. Never log the command
// arguments, raw error, or stack. Pipelines share one elapsed duration.
func logRedisConsumerTimeout(cmd redis.Cmder, elapsed time.Duration, batchSize int) {
	task := "未知"
	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if _, name, ok := strings.Cut(frame.Function, "/service."); ok {
			task = name
			break
		}
		if !more {
			break
		}
	}
	command := strings.ToUpper(cmd.Name())
	if command == "" || len(command) > 32 || strings.Trim(command, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
		command = "未知"
	}
	SysError(fmt.Sprintf("监控消费 Redis 操作超时，任务=%s，命令=%s，耗时=%s，批次命令数=%d", task, command, elapsed, batchSize))
}
