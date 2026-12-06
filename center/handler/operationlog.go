package handler

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/service"
)

// ListOperationLogs 管理端操作日志分页查询。
func (h *Handler) ListOperationLogs(c *gin.Context) {
	from, err := parseOptionalTime(c.Query("from"))
	if err != nil {
		h.fail(c, fmt.Errorf("%w: invalid from", service.ErrBadRequest))
		return
	}
	to, err := parseOptionalTime(c.Query("to"))
	if err != nil {
		h.fail(c, fmt.Errorf("%w: invalid to", service.ErrBadRequest))
		return
	}
	success, err := parseOptionalBool(c.Query("success"))
	if err != nil {
		h.fail(c, fmt.Errorf("%w: invalid success", service.ErrBadRequest))
		return
	}
	q := model.OperationLogQuery{
		Username: strings.TrimSpace(c.Query("username")),
		Action:   strings.TrimSpace(c.Query("action")),
		From:     from,
		To:       to,
		Success:  success,
		Page:     parseIntDefault(c.Query("page"), 1),
		PageSize: parseIntDefault(c.Query("page_size"), 20),
	}
	out, err := h.audit.List(c.Request.Context(), q)
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

func parseOptionalTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, err
	}
	t = t.UTC()
	return &t, nil
}

func parseOptionalBool(raw string) (*bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func parseIntDefault(raw string, def int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}
