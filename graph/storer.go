package graph

import "context"

// Checkpoint 是Storer读写的完整存储envelope；State对实现方保持不透明，实现必须在读写边界隔离State和Shared字节切片。
// Checkpoint is the complete storage envelope read and written by a Storer. State is opaque to the implementation, which must isolate the State and Shared byte slices at the read and write boundary.
type Checkpoint struct {
	GraphId      string
	ThreadId     string
	RunId        string
	CheckpointId string
	Status       int
	State        []byte
	Shared       []byte
}

// Storer 持久化完整checkpoint记录并响应调用方context；读取latest无记录时返回nil，其他读写失败返回实现自己的错误。
// A Storer persists complete checkpoint records and honors the caller's context. Reading the latest record returns nil when none exists. Other read or write failures return the implementation's own error.
type Storer interface {
	Write(ctx context.Context, checkpoint Checkpoint) error
	Read(ctx context.Context, graphId, threadId, checkpointId string) (*Checkpoint, error)
}
