package model

// RoleWorldUnit 是角色持有的世界部队总量；Locked 为已出征/驻防中的数量。
type RoleWorldUnit struct {
	UnitID int64 `json:"unit_id"`
	Count  int64 `json:"count"`
	Locked int64 `json:"locked,omitempty"`
}

// RoleWorldLock 是一次出征锁定的部队，按客户端序号与 world 事件关联。
type RoleWorldLock struct {
	ClientSeq int64           `json:"client_seq"`
	Units     []RoleWorldUnit `json:"units"`
}
