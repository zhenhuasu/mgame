package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/zhenhuasu/mgame/mail/model"
)

func (r *Repo) invalidate(ctx context.Context, roleIDs []int64) {
	if r.cacheTTLSeconds <= 0 || len(roleIDs) == 0 {
		return
	}
	pipe := r.kv.Raw().Pipeline()
	for _, roleID := range roleIDs {
		pipe.Incr(ctx, fmt.Sprintf(versionKeyFmt, roleID))
		pipe.Del(ctx, fmt.Sprintf(unreadKeyFmt, roleID))
	}
	_, _ = pipe.Exec(ctx)
}

func (r *Repo) getListCache(ctx context.Context, roleID int64, in model.ListInput) (*model.ListResult, bool) {
	ver, ok := r.version(ctx, roleID)
	if !ok {
		return nil, false
	}
	key := fmt.Sprintf(listKeyFmt, roleID, ver, in.Offset, in.Limit, in.OnlyUnread)
	raw, err := r.kv.Raw().Get(ctx, key).Bytes()
	if err != nil {
		return nil, false
	}
	var res model.ListResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, false
	}
	return &res, true
}

func (r *Repo) setListCache(ctx context.Context, roleID int64, in model.ListInput, res *model.ListResult) {
	ver, ok := r.version(ctx, roleID)
	if !ok {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return
	}
	key := fmt.Sprintf(listKeyFmt, roleID, ver, in.Offset, in.Limit, in.OnlyUnread)
	_ = r.kv.Raw().Set(ctx, key, raw, time.Duration(r.cacheTTLSeconds)*time.Second).Err()
}

func (r *Repo) version(ctx context.Context, roleID int64) (int64, bool) {
	v, err := r.kv.Raw().Get(ctx, fmt.Sprintf(versionKeyFmt, roleID)).Result()
	if err == goredis.Nil {
		return 0, true
	}
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}
