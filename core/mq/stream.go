package mq

import "time"

// Retention 流保留策略。
type Retention string

const (
	RetentionLimits    Retention = "limits"
	RetentionWorkQueue Retention = "workqueue"
	RetentionInterest  Retention = "interest"
)

// Storage 流存储介质。
type Storage string

const (
	StorageFile   Storage = "file"
	StorageMemory Storage = "memory"
)

// StreamConfig JetStream stream 定义。
type StreamConfig struct {
	Name        string
	Subjects    []string
	Retention   Retention
	Storage     Storage
	MaxAge      time.Duration
	MaxBytes    int64
	Replicas    int
	Description string
}
