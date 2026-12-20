package runtime

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// Sleep 把当前 task 推迟到 duration 秒之后继续。duration 是最早可继续的间隔，实际等待不会更短。
// Sleep defers the current task until duration seconds have elapsed. duration is the earliest it may continue, and the actual wait is not shorter.
//
// duration 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// duration is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// duration 是秒数。小数向 0 取整，负数当 0。0 不停住。停住时这个节点不产生输出。
// duration is a number of seconds. A fractional value is truncated toward zero, and a negative value is treated as 0. 0 does not park. While parked, this node produces no output.
type Sleep struct {
	Duration float64 `json:"duration,omitempty"`
}

func (node Sleep) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"duration": objects.NewValue(node.Duration),
	})
	seconds, err := validation.InputOrZero[float64](input, "duration")
	if err != nil {
		return nil, err
	}
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return nil, fmt.Errorf("input %q must be a number of seconds", "duration")
	}
	seconds = math.Trunc(seconds)
	if seconds < 0 {
		seconds = 0
	}
	if seconds > float64(math.MaxInt64/int64(time.Second)) {
		seconds = float64(math.MaxInt64 / int64(time.Second))
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	sp.Sleep(time.Duration(seconds) * time.Second)
	return nil, nil
}

// SleepUntil 把当前 task 推迟到 at 之后继续。at 是最早可继续的时刻，实际继续不会更早。
// SleepUntil defers the current task until at. at is the earliest it may continue, and it does not continue earlier.
//
// at 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// at is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// at 是 RFC3339 时间，可以带小数秒，必须带数字时区偏移。偏移决定时刻，同一时刻的 Z 和 +08:00 相同。去掉空白后为空、现在或过去的时间不停住。间隔超出 time.Duration 能表示的范围则失败。停住时这个节点不产生输出。
// at is an RFC3339 time. It may include a fractional second and must include a numeric offset. The offset selects the instant, so Z and +08:00 of the same instant match. A blank value, the present, and a past time do not park. A duration that does not fit in time.Duration fails. While parked, this node produces no output.
type SleepUntil struct {
	At string `json:"at,omitempty"`
}

func (node SleepUntil) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"at": objects.NewValue(node.At),
	})
	atText, err := validation.RequireInputType[string](input, "at", "string")
	if err != nil {
		return nil, err
	}
	var wait time.Duration
	atText = strings.TrimSpace(atText)
	if atText != "" {
		at, err := time.Parse(time.RFC3339Nano, atText)
		if err != nil {
			return nil, fmt.Errorf("input %q must be an RFC3339 time", "at")
		}
		now := time.Now()
		if at.After(now) {
			if at.Unix()-now.Unix() >= int64(math.MaxInt64/int64(time.Second)) {
				return nil, fmt.Errorf("input %q is too far in the future", "at")
			}
			wait = at.Sub(now)
		}
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	sp.Sleep(wait)
	return nil, nil
}
