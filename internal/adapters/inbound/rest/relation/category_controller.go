package relation_controller

import (
	"devconnectrelations/internal/application/relations"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

func GetCategoryPage(useCase relations.GetCategoryPage) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ownerID, err := strconv.ParseInt(ctx.Param("fromId"), 10, 64)
		if err != nil || ownerID <= 0 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid profile ID"})
			return
		}
		if err := CompareAndGetUserId(ctx, ownerID); err != nil {
			if err.Error() == "Unauthorized" {
				ctx.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			} else {
				ctx.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
			}
			return
		}
		page, err := strconv.ParseInt(ctx.DefaultQuery("page", "0"), 10, 64)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid page"})
			return
		}
		output, err := useCase.Execute(ctx, ownerID, relations.Category(ctx.Param("category")), page)
		if errors.Is(err, relations.ErrInvalidCategory) || errors.Is(err, relations.ErrInvalidPage) {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to list relations"})
			return
		}
		ctx.JSON(http.StatusOK, output)
	}
}
