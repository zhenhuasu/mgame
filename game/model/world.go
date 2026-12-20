package model

// RoleWorldUnit 是角色持有的世界部队总量；Locked 为已出征/驻防中的数量。
type RoleWorldUnit struct {
	UnitID int64 `json:"unit_id"`
	Count  int64 `json:"count"`
	Locked int64 `json:"locked,omitempty"`
}

// RoleWorldLock 是一次出征锁定的部队。
// ClientSeq 兼容旧事件；LockID 是新的稳定结算键，支持同角色多路出征/集结成员独立解锁。
type RoleWorldLock struct {
	ClientSeq int64           `json:"client_seq"`
	LockID    string          `json:"lock_id,omitempty"`
	RallyID   int64           `json:"rally_id,omitempty"`
	Units     []RoleWorldUnit `json:"units"`
}
