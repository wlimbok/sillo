package storer

import (
	"encoding/json"
	"fmt"

	"github.com/wlimbok/sillo/graph"
)

// ValidateCheckpoint 校验 Storer 写入所需的身份字段和 JSON payload。
// ValidateCheckpoint checks the identity fields and JSON payload required to write a checkpoint.
func ValidateCheckpoint(checkpoint graph.Checkpoint) error {
	if checkpoint.ThreadId == "" {
		return fmt.Errorf("checkpoint thread id is empty")
	}
	if checkpoint.RunId == "" {
		return fmt.Errorf("checkpoint run id is empty")
	}
	if checkpoint.CheckpointId == "" {
		return fmt.Errorf("checkpoint id is empty")
	}
	if !json.Valid(checkpoint.State) {
		return fmt.Errorf("checkpoint state is invalid JSON")
	}
	if !json.Valid(checkpoint.Shared) {
		return fmt.Errorf("checkpoint shared is invalid JSON")
	}
	return nil
}
