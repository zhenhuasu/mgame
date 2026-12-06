package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/model"
)

// ListHotUpdates 管理端热更列表。
func (h *Handler) ListHotUpdates(c *gin.Context) {
	items, err := h.config.ListHotUpdates(c.Request.Context(), c.Query("platform"), c.Query("channel"))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, items)
}

// CreateHotUpdate 管理端创建热更。
func (h *Handler) CreateHotUpdate(c *gin.Context) {
	in := &model.HotUpdate{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.CreateHotUpdate(c.Request.Context(), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// UpdateHotUpdate 管理端更新热更。
func (h *Handler) UpdateHotUpdate(c *gin.Context) {
	in := &model.HotUpdate{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.UpdateHotUpdate(c.Request.Context(), c.Param("id"), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// DeleteHotUpdate 管理端删除热更。
func (h *Handler) DeleteHotUpdate(c *gin.Context) {
	if err := h.config.DeleteHotUpdate(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
