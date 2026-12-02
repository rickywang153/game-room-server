package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"game-room-server/internal/room"
)

type createRoomRequest struct {
	Name       string `json:"name"`
	MaxPlayers int    `json:"maxPlayers"`
	OwnerID    string `json:"ownerId"`
	OwnerName  string `json:"ownerName"`
}

type joinRoomRequest struct {
	PlayerID   string `json:"playerId"`
	PlayerName string `json:"playerName"`
}

type leaveRoomRequest struct {
	PlayerID string `json:"playerId"`
}

type roomResponse struct {
	Room room.RoomSnapshot `json:"room"`
}

type leaveRoomResponse struct {
	Room      *room.RoomSnapshot `json:"room"`
	Dissolved bool               `json:"dissolved"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

type handler struct {
	rooms *room.Service
}

func (h *handler) createRoom(c *gin.Context) {
	var req createRoomRequest
	if !decodeJSON(c, &req) {
		return
	}

	snapshot, err := h.rooms.Create(room.CreateInput{
		Name:       req.Name,
		MaxPlayers: req.MaxPlayers,
		OwnerID:    req.OwnerID,
		OwnerName:  req.OwnerName,
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, roomResponse{Room: snapshot})
}

func (h *handler) getRoom(c *gin.Context) {
	snapshot, err := h.rooms.Get(c.Param("roomId"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, roomResponse{Room: snapshot})
}

func (h *handler) joinRoom(c *gin.Context) {
	var req joinRoomRequest
	if !decodeJSON(c, &req) {
		return
	}

	snapshot, err := h.rooms.Join(c.Param("roomId"), req.PlayerID, req.PlayerName)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, roomResponse{Room: snapshot})
}

func (h *handler) leaveRoom(c *gin.Context) {
	var req leaveRoomRequest
	if !decodeJSON(c, &req) {
		return
	}

	result, err := h.rooms.Leave(c.Param("roomId"), req.PlayerID)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, leaveRoomResponse{Room: result.Room, Dissolved: result.Dissolved})
}

func decodeJSON(c *gin.Context, dst any) bool {
	// A small cap is enough for this API and avoids unbounded body reads.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := c.ShouldBindJSON(dst); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "request body must be valid JSON")
		return false
	}
	return true
}

func writeServiceError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, room.ErrInvalidInput):
		var validationErr *room.ValidationError
		if errors.As(err, &validationErr) {
			writeError(c, http.StatusBadRequest, "INVALID_REQUEST", validationErr.Error())
			return
		}
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, room.ErrRoomNotFound):
		writeError(c, http.StatusNotFound, "ROOM_NOT_FOUND", "room not found")
	case errors.Is(err, room.ErrRoomFull):
		writeError(c, http.StatusConflict, "ROOM_FULL", "room is full")
	case errors.Is(err, room.ErrPlayerAlreadyJoined):
		writeError(c, http.StatusConflict, "PLAYER_ALREADY_JOINED", "player already joined this room")
	case errors.Is(err, room.ErrPlayerNotInRoom):
		writeError(c, http.StatusNotFound, "PLAYER_NOT_IN_ROOM", "player is not in this room")
	default:
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func writeError(c *gin.Context, status int, code, message string) {
	c.JSON(status, errorResponse{Error: errorBody{Code: code, Message: message}})
}
