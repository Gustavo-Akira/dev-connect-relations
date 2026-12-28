package relation_controller

import (
	relation_dto "devconnectrelations/internal/adapters/inbound/rest/relation/dto"
	usecases "devconnectrelations/internal/application/relations"
	"devconnectrelations/internal/domain/profile_relation/relation"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type RelationController struct {
	service             relation.IRelationService
	getRelationsUseCase usecases.IGetRelationsPaged
}

func CreateNewRelationsController(service relation.IRelationService, getRelationUseCase usecases.IGetRelationsPaged) *RelationController {
	return &RelationController{service: service, getRelationsUseCase: getRelationUseCase}
}

func (c *RelationController) CreateRelation(ctx *gin.Context) {
	var createDTO relation_dto.CreateRelationDTO

	if err := ctx.ShouldBind(&createDTO); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	authError := CompareAndGetUserId(ctx, createDTO.FromId)
	if authError != nil {
		if authError.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": authError.Error()})
		} else {
			ctx.JSON(http.StatusForbidden, gin.H{"error": authError.Error()})
		}
		return
	}

	newRelation, formatError := relation.NewRelation(createDTO.FromId, createDTO.TargetId, relation.RelationType(strings.ToUpper(createDTO.RelationType)), relation.RelationStatusPending)
	if formatError != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": formatError.Error()})
		return
	}
	savedRelation, createError := c.service.CreateRelation(ctx, *newRelation)
	if createError != nil {
		if errors.Is(createError, relation.ErrActiveBlock) {
			ctx.JSON(http.StatusConflict, gin.H{"error": "Active block prevents relation creation"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": createError.Error()})
		return
	}
	ctx.JSON(http.StatusCreated, savedRelation)
}

func (c *RelationController) GetAllRelationsByFromId(ctx *gin.Context) {
	fromId := ctx.Param("fromId")
	page := ctx.DefaultQuery("page", "0")

	parsedPage, parsedPageError := strconv.ParseInt(page, 10, 64)
	if parsedPageError != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": parsedPageError.Error()})
		return
	}
	parsedInt, parsedError := strconv.ParseInt(fromId, 10, 64)
	if parsedError != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": parsedError.Error()})
		return
	}
	authError := CompareAndGetUserId(ctx, parsedInt)
	if authError != nil {
		if authError.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": authError.Error()})
		} else {
			ctx.JSON(http.StatusOK, gin.H{"error": authError.Error()})
		}
		return
	}
	relations, err := c.getRelationsUseCase.Execute(ctx, usecases.GetRelationsPagedInput{FromID: int64(parsedInt), Page: parsedPage})
	if errors.Is(err, usecases.ErrInvalidPage) {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, relations)
}

func (c *RelationController) AcceptRelation(ctx *gin.Context) {
	fromId := ctx.Param("fromId")
	toId := ctx.Param("toId")
	parsedFromId, parsedFromError := strconv.ParseInt(fromId, 10, 64)
	parsedToId, parsedToError := strconv.ParseInt(toId, 10, 64)
	if parsedFromError != nil || parsedToError != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid fromId or toId"})
		return
	}
	authError := CompareAndGetUserId(ctx, parsedToId)
	if authError != nil {
		if authError.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": authError.Error()})
		} else {
			ctx.JSON(http.StatusForbidden, gin.H{"error": authError.Error()})
		}
		return
	}

	err := c.service.AcceptRelation(ctx, parsedFromId, parsedToId)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "Relation accepted successfully"})
}

func (c *RelationController) RejectRelation(ctx *gin.Context) {
	fromID, fromErr := strconv.ParseInt(ctx.Param("fromId"), 10, 64)
	toID, toErr := strconv.ParseInt(ctx.Param("toId"), 10, 64)
	if fromErr != nil || toErr != nil || fromID <= 0 || toID <= 0 || fromID == toID {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid fromId or toId"})
		return
	}
	if err := CompareAndGetUserId(ctx, toID); err != nil {
		if err.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		} else {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		}
		return
	}
	if err := c.service.RejectRelation(ctx, fromID, toID); err != nil {
		if errors.Is(err, relation.ErrNoPendingRelation) {
			ctx.JSON(http.StatusConflict, gin.H{"error": "No pending friendship request to reject"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to reject relation"})
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *RelationController) CancelRelation(ctx *gin.Context) {
	fromID, fromErr := strconv.ParseInt(ctx.Param("fromId"), 10, 64)
	toID, toErr := strconv.ParseInt(ctx.Param("toId"), 10, 64)
	if fromErr != nil || toErr != nil || fromID <= 0 || toID <= 0 || fromID == toID {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid fromId or toId"})
		return
	}
	if err := CompareAndGetUserId(ctx, fromID); err != nil {
		if err.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		} else {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		}
		return
	}
	if err := c.service.CancelRelation(ctx, fromID, toID); err != nil {
		if errors.Is(err, relation.ErrNoPendingRelation) {
			ctx.JSON(http.StatusConflict, gin.H{"error": "No pending friendship request to cancel"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to cancel relation"})
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *RelationController) Unblock(ctx *gin.Context) {
	fromID, fromErr := strconv.ParseInt(ctx.Param("fromId"), 10, 64)
	toID, toErr := strconv.ParseInt(ctx.Param("toId"), 10, 64)
	if fromErr != nil || toErr != nil || fromID <= 0 || toID <= 0 || fromID == toID {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid fromId or toId"})
		return
	}
	if err := CompareAndGetUserId(ctx, fromID); err != nil {
		if err.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		} else {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		}
		return
	}
	if err := c.service.Unblock(ctx, fromID, toID); err != nil {
		if errors.Is(err, relation.ErrNoOwnedBlock) {
			ctx.JSON(http.StatusConflict, gin.H{"error": "No owned block to remove"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to remove block"})
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *RelationController) Unfriend(ctx *gin.Context) {
	fromID, fromErr := strconv.ParseInt(ctx.Param("fromId"), 10, 64)
	toID, toErr := strconv.ParseInt(ctx.Param("toId"), 10, 64)
	if fromErr != nil || toErr != nil || fromID <= 0 || toID <= 0 || fromID == toID {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid fromId or toId"})
		return
	}
	if err := CompareAndGetUserId(ctx, fromID); err != nil {
		if err.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}
		if err := CompareAndGetUserId(ctx, toID); err != nil {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
			return
		}
	}
	if err := c.service.Unfriend(ctx, fromID, toID); err != nil {
		if errors.Is(err, relation.ErrNoAcceptedFriendship) {
			ctx.JSON(http.StatusConflict, gin.H{"error": "No accepted friendship to remove"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to remove friendship"})
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *RelationController) GetAllRelationPendingByFromId(ctx *gin.Context) {
	fromId := ctx.Param("fromId")

	parsedInt, parsedError := strconv.ParseInt(fromId, 10, 64)
	if parsedError != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": parsedError.Error()})
		return
	}
	authError := CompareAndGetUserId(ctx, parsedInt)
	if authError != nil {
		if authError.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": authError.Error()})
		} else {
			ctx.JSON(http.StatusForbidden, gin.H{"error": authError.Error()})
		}
		return
	}
	relations, err := c.service.GetAllRelationPendingByFromId(ctx, int64(parsedInt))
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"relations": relations})
}

func (c *RelationController) GetRelationByFromIdAndToId(ctx *gin.Context) {
	fromId := ctx.Param("fromId")
	toId := ctx.Param("toId")
	parsedFromId, parsedFromError := strconv.ParseInt(fromId, 10, 64)
	parsedToId, parsedToError := strconv.ParseInt(toId, 10, 64)
	if parsedFromError != nil || parsedToError != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid fromId or toId"})
		return
	}
	authError := CompareAndGetUserId(ctx, parsedFromId)
	if authError != nil {
		if authError.Error() == "Unauthorized" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": authError.Error()})
		} else {
			ctx.JSON(http.StatusForbidden, gin.H{"error": authError.Error()})
		}
		return
	}
	relation, err := c.service.GetRelationByFromIdAndToId(ctx, parsedFromId, parsedToId)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, relation)
}

func CompareAndGetUserId(ctx *gin.Context, comparedId int64) error {
	userIDv, exists := ctx.Get("userId")

	if !exists {
		return errors.New("Unauthorized")
	}
	userId := *userIDv.(*int64)
	if userId != comparedId {
		return errors.New("Forbidden " + strconv.FormatInt(userId, 10) + " " + strconv.FormatInt(comparedId, 10))
	}

	return nil
}
