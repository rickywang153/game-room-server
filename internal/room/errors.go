package room

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidInput is the sentinel wrapped by every validation error.
	ErrInvalidInput = errors.New("invalid input")
	// ErrRoomNotFound means the room does not exist or has been dissolved.
	ErrRoomNotFound = errors.New("room not found")
	// ErrRoomFull means the room already has maxPlayers players.
	ErrRoomFull = errors.New("room is full")
	// ErrPlayerAlreadyJoined means the player is already a room member.
	ErrPlayerAlreadyJoined = errors.New("player already joined")
	// ErrPlayerNotInRoom means the player is not a member of the room.
	ErrPlayerNotInRoom = errors.New("player is not in room")
)

// ValidationError describes one invalid request field.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Unwrap lets callers match all validation failures with errors.Is(err, ErrInvalidInput).
func (e *ValidationError) Unwrap() error {
	return ErrInvalidInput
}

func invalid(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}
