package api

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ppxb/miyabi/internal/catalogue"
	"github.com/ppxb/miyabi/internal/domain"
	"github.com/ppxb/miyabi/internal/javdb"
)

type javdbSessionManager interface {
	JavDBSessionStatus(context.Context) javdb.SessionStatus
	CheckJavDBSession(context.Context) (javdb.SessionStatus, error)
	LoginJavDBSession(context.Context, string, string) error
	LogoutJavDB(context.Context) error
	SearchWithJavDBSession(context.Context, string, domain.SearchOptions) ([]catalogue.Movie, error)
}

func javdbSessionResponse(status javdb.SessionStatus) gin.H {
	return gin.H{"configured": status != javdb.SessionSignedOut, "status": status}
}

func registerJavDBSession(settings *gin.RouterGroup, catalogue CatalogueManager) {
	service, ok := catalogue.(javdbSessionManager)
	if !ok {
		return
	}
	group := settings.Group("/javdb/session")
	group.GET("", func(c *gin.Context) {
		respond(c, javdbSessionResponse(service.JavDBSessionStatus(c.Request.Context())), nil)
	})
	group.POST("/check", func(c *gin.Context) {
		status, err := service.CheckJavDBSession(c.Request.Context())
		respond(c, javdbSessionResponse(status), err)
	})
	group.POST("/search", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
		input, ok := bindJSON[struct {
			Query    string `json:"q" binding:"required,max=256"`
			Page     int    `json:"page" binding:"required,min=1"`
			Limit    int    `json:"limit" binding:"required,min=1,max=100"`
			SameCode bool   `json:"same_code"`
		}](c)
		if !ok {
			return
		}
		movies, err := service.SearchWithJavDBSession(c.Request.Context(), input.Query, domain.SearchOptions{
			Page: input.Page, Limit: input.Limit,
		})
		if err == nil && input.SameCode {
			movies = filterSameCode(movies, input.Query)
		}
		respond(c, movies, err)
	})
	group.POST("", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
		variables, ok := bindJSON[struct {
			Username string `json:"username" binding:"required,max=254"`
			Password string `json:"password" binding:"required,max=1024"`
		}](c)
		if !ok {
			return
		}
		err := service.LoginJavDBSession(c.Request.Context(), variables.Username, variables.Password)
		respond(c, javdbSessionResponse(javdb.SessionSignedIn), err)
	})
	group.DELETE("", func(c *gin.Context) {
		err := service.LogoutJavDB(c.Request.Context())
		respond(c, javdbSessionResponse(javdb.SessionSignedOut), err)
	})
}
