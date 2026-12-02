package room

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultMaxPlayers  = 4
	minMaxPlayers      = 2
	maxMaxPlayers      = 8
	maxRoomNameRunes   = 64
	maxPlayerNameRunes = 32
)

// CreateInput contains the caller-supplied fields for a new room. The owner is
// automatically the first player in the room.
type CreateInput struct {
	Name       string
	MaxPlayers int
	OwnerID    string
	OwnerName  string
}

// LeaveResult describes the room after a player leaves. Room is nil when the
// last player left and the room was dissolved.
type LeaveResult struct {
	Room      *RoomSnapshot
	Dissolved bool
}

// Service is an in-memory room store. It is safe for concurrent use.
type Service struct {
	mu    sync.RWMutex
	rooms map[string]*Room
	now   func() time.Time
	newID func() (string, error)
}

// NewService returns an empty room service.
func NewService() *Service {
	return &Service{
		rooms: make(map[string]*Room),
		now:   func() time.Time { return time.Now().UTC() },
		newID: newRoomID,
	}
}

// Create validates input, creates a room, and adds the owner as its first
// member.
func (s *Service) Create(input CreateInput) (RoomSnapshot, error) {
	name := strings.TrimSpace(input.Name)
	ownerID := strings.TrimSpace(input.OwnerID)
	ownerName := strings.TrimSpace(input.OwnerName)

	if err := validateRoomName(name); err != nil {
		return RoomSnapshot{}, err
	}
	maxPlayers, err := normalizeMaxPlayers(input.MaxPlayers)
	if err != nil {
		return RoomSnapshot{}, err
	}
	if err := validatePlayerID(ownerID); err != nil {
		return RoomSnapshot{}, err
	}
	if err := validatePlayerName(ownerName); err != nil {
		return RoomSnapshot{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// 128 random bits make collisions practically impossible, but checking
	// the map keeps the service correct even with an injected ID generator.
	var id string
	for attempt := 0; attempt < 5; attempt++ {
		id, err = s.newID()
		if err != nil {
			return RoomSnapshot{}, fmt.Errorf("generate room id: %w", err)
		}
		if _, exists := s.rooms[id]; !exists {
			break
		}
		id = ""
	}
	if id == "" {
		return RoomSnapshot{}, fmt.Errorf("generate room id: too many collisions")
	}

	r := newRoom(id, name, maxPlayers, ownerID, ownerName, s.now())
	s.rooms[id] = r
	return r.snapshot(), nil
}

// Join adds a player to a room. Capacity checking and insertion happen under
// the same room lock, so concurrent joins cannot overfill a room.
func (s *Service) Join(roomID, playerID, playerName string) (RoomSnapshot, error) {
	roomID = strings.TrimSpace(roomID)
	playerID = strings.TrimSpace(playerID)
	playerName = strings.TrimSpace(playerName)

	if roomID == "" {
		return RoomSnapshot{}, invalid("roomId", "must not be empty")
	}
	if err := validatePlayerID(playerID); err != nil {
		return RoomSnapshot{}, err
	}
	if err := validatePlayerName(playerName); err != nil {
		return RoomSnapshot{}, err
	}

	// Keep the service read lock until the room lock has been acquired. This
	// prevents a concurrent last-player leave from deleting the room between
	// the lookup and the join.
	s.mu.RLock()
	defer s.mu.RUnlock()

	r, ok := s.rooms[roomID]
	if !ok {
		return RoomSnapshot{}, ErrRoomNotFound
	}
	return r.join(playerID, playerName, s.now())
}

// Leave removes a player. If the owner leaves, ownership is transferred to the
// earliest remaining member; if the room becomes empty, it is dissolved.
func (s *Service) Leave(roomID, playerID string) (LeaveResult, error) {
	roomID = strings.TrimSpace(roomID)
	playerID = strings.TrimSpace(playerID)

	if roomID == "" {
		return LeaveResult{}, invalid("roomId", "must not be empty")
	}
	if playerID == "" {
		return LeaveResult{}, invalid("playerId", "must not be empty")
	}

	s.mu.RLock()
	r, ok := s.rooms[roomID]
	if !ok {
		s.mu.RUnlock()
		return LeaveResult{}, ErrRoomNotFound
	}
	snapshot, dissolved, err := r.leave(playerID)
	s.mu.RUnlock()
	if err != nil {
		return LeaveResult{}, err
	}
	if !dissolved {
		return LeaveResult{Room: &snapshot}, nil
	}

	// A join may have slipped in after r.leave released its room lock. Taking
	// the service write lock makes room deletion atomic with respect to joins,
	// and re-checking emptiness prevents deleting a room that just got a new
	// member.
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, exists := s.rooms[roomID]; exists && current == r && r.isEmpty() {
		delete(s.rooms, roomID)
	}
	return LeaveResult{Dissolved: true}, nil
}

// Get returns a snapshot of one room.
func (s *Service) Get(roomID string) (RoomSnapshot, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return RoomSnapshot{}, invalid("roomId", "must not be empty")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.rooms[roomID]
	if !ok {
		return RoomSnapshot{}, ErrRoomNotFound
	}
	return r.snapshot(), nil
}

// Count returns the number of live rooms. It is primarily useful to tests and
// operational diagnostics.
func (s *Service) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.rooms)
}

func validateRoomName(name string) error {
	if name == "" {
		return invalid("name", "must not be empty")
	}
	if utf8.RuneCountInString(name) > maxRoomNameRunes {
		return invalid("name", fmt.Sprintf("must be at most %d characters", maxRoomNameRunes))
	}
	return nil
}

func normalizeMaxPlayers(n int) (int, error) {
	if n == 0 {
		return defaultMaxPlayers, nil
	}
	if n < minMaxPlayers || n > maxMaxPlayers {
		return 0, invalid("maxPlayers", fmt.Sprintf("must be between %d and %d", minMaxPlayers, maxMaxPlayers))
	}
	return n, nil
}

func validatePlayerID(id string) error {
	if id == "" {
		return invalid("playerId", "must not be empty")
	}
	if len(id) > 64 {
		return invalid("playerId", "must be at most 64 bytes")
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' && r != '-' {
			return invalid("playerId", "may contain only letters, digits, '_' and '-'")
		}
	}
	return nil
}

func validatePlayerName(name string) error {
	if name == "" {
		return invalid("playerName", "must not be empty")
	}
	if utf8.RuneCountInString(name) > maxPlayerNameRunes {
		return invalid("playerName", fmt.Sprintf("must be at most %d characters", maxPlayerNameRunes))
	}
	return nil
}

func newRoomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "room_" + hex.EncodeToString(b[:]), nil
}
