package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"game-room-server/internal/room"
)

// NewRouter wires the HTTP API to the room service.
func NewRouter(rooms *room.Service) *gin.Engine {
	engine := gin.New()
	engine.Use(gin.Logger(), gin.Recovery())
	engine.HandleMethodNotAllowed = true

	engine.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	h := &handler{rooms: rooms}
	api := engine.Group("/api/v1")
	{
		api.POST("/rooms", h.createRoom)
		api.GET("/rooms/:roomId", h.getRoom)
		api.POST("/rooms/:roomId/join", h.joinRoom)
		api.POST("/rooms/:roomId/leave", h.leaveRoom)
	}

	registerFrontend(engine)

	engine.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "NOT_FOUND", "route not found")
	})
	engine.NoMethod(func(c *gin.Context) {
		writeError(c, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	})

	return engine
}

// NewHTTPServer builds a server with conservative timeouts. It is kept here so
// cmd/server and tests share the same transport configuration.
func NewHTTPServer(addr string, rooms *room.Service) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           NewRouter(rooms),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
