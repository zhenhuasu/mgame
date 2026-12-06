package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/model"
)

// ListActivities 管理端活动列表。
func (h *Handler) ListActivities(c *gin.Context) {
	items, err := h.config.ListActivities(c.Request.Context(), c.Query("status"))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, items)
}

// CreateActivity 管理端创建活动。
func (h *Handler) CreateActivity(c *gin.Context) {
	in := &model.ActivityConfig{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.CreateActivity(c.Request.Context(), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// UpdateActivity 管理端更新活动。
func (h *Handler) UpdateActivity(c *gin.Context) {
	in := &model.ActivityConfig{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.UpdateActivity(c.Request.Context(), c.Param("id"), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// DeleteActivity 管理端删除活动。
func (h *Handler) DeleteActivity(c *gin.Context) {
	if err := h.config.DeleteActivity(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
