package middlewares

import (
	"errors"
	"net/http"

	authclient "devconnectrelations/internal/domain/auth"

	"github.com/gin-gonic/gin"
)

type AuthMiddleware struct {
	Client authclient.AuthClient
}

func NewAuthMiddleware(c authclient.AuthClient) *AuthMiddleware {
	return &AuthMiddleware{Client: c}
}

func (a *AuthMiddleware) Handler() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		token, err := ctx.Cookie("jwt")
		if token == "" || err != nil {
			ctx.Next()
			return
		}
		user_id, err := a.Client.GetProfile(token)
		if err != nil {
			if errors.Is(err, authclient.ErrUnauthorized) {
				ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			} else {
				ctx.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"error": "Authentication service unavailable"})
			}
			return
		}
		if user_id == nil || *user_id <= 0 {
			ctx.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"error": "Invalid authentication response"})
			return
		}
		ctx.Set("userId", user_id)
		ctx.Next()
	}
}
