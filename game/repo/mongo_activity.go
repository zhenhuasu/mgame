package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/game/model"
)

// UpdateRoleActivities 仅更新内嵌活动进度（不触碰成长/任务/库存字段）
func (r *mongoRepo) UpdateRoleActivities(ctx context.Context, role *model.Role) error {
	activities := make([]roleActivityDoc, 0, len(role.Activities))
	for _, a := range role.Activities {
		activities = append(activities, roleActivityDoc{
			ActivityID: a.ActivityID, RoundStart: a.RoundStart, Progress: a.Progress,
			Claimed: a.Claimed, LastLoginDate: a.LastLoginDate,
		})
	}
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{"activities": activities, "updated_at": time.Now()}},
	)
	if err != nil {
		return fmt.Errorf("update role activities %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}
