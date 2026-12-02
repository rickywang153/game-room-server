package room

import (
	"sort"
	"sync"
	"time"
)

// RoomStatus is the lifecycle state of a room.
type RoomStatus string

const (
	RoomStatusWaiting RoomStatus = "waiting"
)

// PlayerStatus is the presence state of a player inside a room.
type PlayerStatus string

const (
	PlayerStatusOnline PlayerStatus = "online"
)

// Player is an immutable API view of a room member.
type Player struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Status   PlayerStatus `json:"status"`
	JoinedAt time.Time    `json:"joinedAt"`
}

// RoomSnapshot is an immutable view of a room at one point in time.
type RoomSnapshot struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	MaxPlayers  int        `json:"maxPlayers"`
	PlayerCount int        `json:"playerCount"`
	OwnerID     string     `json:"ownerId"`
	Status      RoomStatus `json:"status"`
	Players     []Player   `json:"players"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type member struct {
	id       string
	name     string
	status   PlayerStatus
	joinedAt time.Time
	sequence uint64
}

// Room owns its members. The room lock is intentionally finer-grained than
// the service lock so joins to different rooms do not block each other.
type Room struct {
	mu         sync.RWMutex
	id         string
	name       string
	maxPlayers int
	ownerID    string
	status     RoomStatus
	players    map[string]*member
	createdAt  time.Time
	nextSeq    uint64
	closed     bool
}

func newRoom(id, name string, maxPlayers int, ownerID, ownerName string, now time.Time) *Room {
	r := &Room{
		id:         id,
		name:       name,
		maxPlayers: maxPlayers,
		ownerID:    ownerID,
		status:     RoomStatusWaiting,
		players:    make(map[string]*member, maxPlayers),
		createdAt:  now,
	}
	r.addMemberLocked(ownerID, ownerName, now)
	return r
}

func (r *Room) addMemberLocked(playerID, playerName string, now time.Time) {
	r.nextSeq++
	r.players[playerID] = &member{
		id:       playerID,
		name:     playerName,
		status:   PlayerStatusOnline,
		joinedAt: now,
		sequence: r.nextSeq,
	}
}

func (r *Room) join(playerID, playerName string, now time.Time) (RoomSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return RoomSnapshot{}, ErrRoomNotFound
	}
	if _, ok := r.players[playerID]; ok {
		return RoomSnapshot{}, ErrPlayerAlreadyJoined
	}
	if len(r.players) >= r.maxPlayers {
		return RoomSnapshot{}, ErrRoomFull
	}

	r.addMemberLocked(playerID, playerName, now)
	return r.snapshotLocked(), nil
}

func (r *Room) leave(playerID string) (snapshot RoomSnapshot, dissolved bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.players[playerID]; !ok {
		return RoomSnapshot{}, false, ErrPlayerNotInRoom
	}

	delete(r.players, playerID)
	if len(r.players) == 0 {
		// Marking the room closed under the same lock as the membership change
		// makes the "dissolved" result truthful even if a join races with the
		// service-level map deletion.
		r.closed = true
		return RoomSnapshot{}, true, nil
	}

	// Keep the room usable when its owner leaves: the earliest remaining
	// member becomes the new owner.
	if r.ownerID == playerID {
		r.ownerID = r.earliestMemberIDLocked()
	}
	return r.snapshotLocked(), false, nil
}

func (r *Room) earliestMemberIDLocked() string {
	var (
		ownerID  string
		earliest uint64
	)
	for id, p := range r.players {
		if ownerID == "" || p.sequence < earliest {
			ownerID = id
			earliest = p.sequence
		}
	}
	return ownerID
}

func (r *Room) snapshot() RoomSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.snapshotLocked()
}

func (r *Room) snapshotLocked() RoomSnapshot {
	members := make([]*member, 0, len(r.players))
	for _, p := range r.players {
		members = append(members, p)
	}
	// Map iteration is random; join sequence makes API responses and tests
	// predictable.
	sort.Slice(members, func(i, j int) bool {
		return members[i].sequence < members[j].sequence
	})

	players := make([]Player, 0, len(members))
	for _, p := range members {
		players = append(players, Player{
			ID:       p.id,
			Name:     p.name,
			Status:   p.status,
			JoinedAt: p.joinedAt,
		})
	}

	return RoomSnapshot{
		ID:          r.id,
		Name:        r.name,
		MaxPlayers:  r.maxPlayers,
		PlayerCount: len(players),
		OwnerID:     r.ownerID,
		Status:      r.status,
		Players:     players,
		CreatedAt:   r.createdAt,
	}
}

func (r *Room) isEmpty() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.players) == 0
}
