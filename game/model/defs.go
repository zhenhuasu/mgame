package model

import (
	"time"

	"github.com/zhenhuasu/mgame/gamedata"
)

type ItemDef struct {
	ID          int64
	Name        string
	Desc        string
	Type        gamedata.ItemType
	Usable      bool
	EffectType  gamedata.ItemEffectType
	EffectValue int64
}

type TaskDef struct {
	ID            string
	Name          string
	Desc          string
	ConditionType gamedata.TaskConditionType
	Target        int64
	Rewards       []TaskReward
	PrevTaskID    string
}

type ActivityDef struct {
	ID            string
	Name          string
	Desc          string
	State         int32
	StartAt       time.Time
	EndAt         time.Time
	ConditionType gamedata.ActivityConditionType
	Target        int64
	Rewards       []TaskReward
}
