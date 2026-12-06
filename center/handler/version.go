package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/model"
)

// ListVersions 管理端版本列表。
func (h *Handler) ListVersions(c *gin.Context) {
	items, err := h.config.ListVersions(c.Request.Context(), c.Query("platform"), c.Query("channel"))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, items)
}

// CreateVersion 管理端创建版本。
func (h *Handler) CreateVersion(c *gin.Context) {
	in := &model.ClientVersion{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.CreateVersion(c.Request.Context(), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// UpdateVersion 管理端更新版本。
func (h *Handler) UpdateVersion(c *gin.Context) {
	in := &model.ClientVersion{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.UpdateVersion(c.Request.Context(), c.Param("id"), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// DeleteVersion 管理端删除版本。
func (h *Handler) DeleteVersion(c *gin.Context) {
	if err := h.config.DeleteVersion(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
