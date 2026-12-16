package model

// OutboxState 是可靠事件投递状态。
type OutboxState uint8

const (
	OutboxPending OutboxState = 0
	OutboxAcked   OutboxState = 1
	OutboxDead    OutboxState = 2
)

// OutboxEvent 是 world → game 的可靠事件。
type OutboxEvent struct {
	EventID       int64       `bson:"event_id" json:"event_id"`
	WorldID       int64       `bson:"world_id" json:"world_id"`
	RoleID        int64       `bson:"role_id" json:"role_id"`
	Type          int32       `bson:"type" json:"type"`
	Payload       []byte      `bson:"payload" json:"payload"`
	State         OutboxState `bson:"state" json:"state"`
	Attempts      int32       `bson:"attempts" json:"attempts"`
	Reason        string      `bson:"reason,omitempty" json:"reason,omitempty"`
	NextRetryAtMS int64       `bson:"next_retry_at_ms" json:"next_retry_at_ms"`
	CreatedAtMS   int64       `bson:"created_at_ms" json:"created_at_ms"`
	UpdatedAtMS   int64       `bson:"updated_at_ms" json:"updated_at_ms"`
}
