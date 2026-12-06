package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/model"
)

// ListGifts 管理端礼包列表。
func (h *Handler) ListGifts(c *gin.Context) {
	items, err := h.config.ListGifts(c.Request.Context(), c.Query("status"))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, items)
}

// CreateGift 管理端创建礼包。
func (h *Handler) CreateGift(c *gin.Context) {
	in := &model.GiftPack{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.CreateGift(c.Request.Context(), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// UpdateGift 管理端更新礼包。
func (h *Handler) UpdateGift(c *gin.Context) {
	in := &model.GiftPack{}
	if !bind(c, in) {
		return
	}
	out, err := h.config.UpdateGift(c.Request.Context(), c.Param("id"), in, actor(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// DeleteGift 管理端删除礼包。
func (h *Handler) DeleteGift(c *gin.Context) {
	if err := h.config.DeleteGift(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
