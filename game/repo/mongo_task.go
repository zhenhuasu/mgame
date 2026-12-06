package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/game/model"
)

// UpdateRoleTasks 仅更新内嵌任务进度（不触碰成长字段）
func (r *mongoRepo) UpdateRoleTasks(ctx context.Context, role *model.Role) error {
	tasks := make([]roleTaskDoc, 0, len(role.Tasks))
	for _, t := range role.Tasks {
		tasks = append(tasks, roleTaskDoc{
			TaskID: t.TaskID, Progress: t.Progress, Status: int32(t.Status),
		})
	}
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{"tasks": tasks, "updated_at": time.Now()}},
	)
	if err != nil {
		return fmt.Errorf("update role tasks %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}
