package service

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/zhenhuasu/mgame/center/model"
)

var (
	// ErrBadRequest 配置字段非法。
	ErrBadRequest = errors.New("bad request")
)

func validateRewards(rs []model.Reward) error {
	for i := range rs {
		r := &rs[i]
		r.Type = strings.ToLower(strings.TrimSpace(r.Type))
		if r.Type != "item" && r.Type != "currency" {
			return fmt.Errorf("%w: reward[%d].type must be item|currency", ErrBadRequest, i)
		}
		if r.ID <= 0 || r.Count <= 0 {
			return fmt.Errorf("%w: reward[%d] id/count must be > 0", ErrBadRequest, i)
		}
	}
	return nil
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("must be http:// or https://")
	}
	return nil
}
