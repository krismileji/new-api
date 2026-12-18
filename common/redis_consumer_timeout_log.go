package common

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
)

// Resolve the monitor caller only on a deadline. Never log the command
// arguments, raw error, or stack. Pipelines share one elapsed duration.
func logRedisMonitorTimeout(role RedisClientRole, cmd redis.Cmder, elapsed time.Duration, batchSize int) {
	var label string
	switch role {
	case RedisClientRoleMonitorConsumer:
		label = "监控消费"
	case RedisClientRoleMonitorRead:
		label = "监控读取"
	default:
		return
	}
	task := "未知"
	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		caller := frame.Function[strings.LastIndexByte(frame.Function, '/')+1:]
		if name, ok := strings.CutPrefix(caller, "service."); ok {
			task = name
			break
		}
		if role == RedisClientRoleMonitorRead && (strings.HasPrefix(caller, "model.") || strings.HasPrefix(caller, "perf_metrics.")) {
			task = caller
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
	SysError(fmt.Sprintf("%s Redis 操作超时，任务=%s，命令=%s，耗时=%s，批次命令数=%d", label, task, command, elapsed, batchSize))
}
