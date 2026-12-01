package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetTokenDisplayOrder(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items, err := model.GetTokenDisplayOrder(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"items": items})
}

func UpdateTokenDisplayOrder(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256*1024)
	var input struct {
		IDs *[]int `json:"ids"`
	}
	if err := common.DecodeJson(c.Request.Body, &input); err != nil || input.IDs == nil {
		common.ApiErrorMsg(c, "请提供完整的密钥 ID 顺序")
		return
	}
	if err := model.UpdateTokenDisplayOrder(c.GetInt("id"), *input.IDs); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
