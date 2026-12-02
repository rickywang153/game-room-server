package room

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func createRoom(t *testing.T, svc *Service, maxPlayers int) RoomSnapshot {
	t.Helper()
	snapshot, err := svc.Create(CreateInput{
		Name:       "测试房间",
		MaxPlayers: maxPlayers,
		OwnerID:    "owner_1",
		OwnerName:  "Alice",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return snapshot
}

func TestCreateRoom(t *testing.T) {
	svc := NewService()

	snapshot, err := svc.Create(CreateInput{
		Name:       "  周末开黑房  ",
		MaxPlayers: 3,
		OwnerID:    "owner_1",
		OwnerName:  "  Alice  ",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if !strings.HasPrefix(snapshot.ID, "room_") {
		t.Errorf("room ID = %q, want room_ prefix", snapshot.ID)
	}
	if snapshot.Name != "周末开黑房" {
		t.Errorf("room name = %q, want trimmed name", snapshot.Name)
	}
	if snapshot.MaxPlayers != 3 {
		t.Errorf("MaxPlayers = %d, want 3", snapshot.MaxPlayers)
	}
	if snapshot.PlayerCount != 1 || len(snapshot.Players) != 1 {
		t.Fatalf("player count = %d/%d, want 1/1", snapshot.PlayerCount, len(snapshot.Players))
	}
	if snapshot.OwnerID != "owner_1" {
		t.Errorf("OwnerID = %q, want owner_1", snapshot.OwnerID)
	}
	if snapshot.Players[0].ID != "owner_1" || snapshot.Players[0].Name != "Alice" {
		t.Errorf("owner = %+v, want owner_1/Alice", snapshot.Players[0])
	}
	if snapshot.Status != RoomStatusWaiting {
		t.Errorf("Status = %q, want %q", snapshot.Status, RoomStatusWaiting)
	}
	if snapshot.CreatedAt.IsZero() {
		t.Error("CreatedAt is zero")
	}

	got, err := svc.Get(snapshot.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.ID != snapshot.ID || got.PlayerCount != 1 {
		t.Errorf("Get() = %+v, want same room with one player", got)
	}
	if svc.Count() != 1 {
		t.Errorf("Count() = %d, want 1", svc.Count())
	}
}

func TestCreateRoomUsesDefaultCapacity(t *testing.T) {
	svc := NewService()
	snapshot, err := svc.Create(CreateInput{
		Name:      "default",
		OwnerID:   "owner_1",
		OwnerName: "Alice",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if snapshot.MaxPlayers != defaultMaxPlayers {
		t.Errorf("MaxPlayers = %d, want %d", snapshot.MaxPlayers, defaultMaxPlayers)
	}
}

func TestCreateRoomValidation(t *testing.T) {
	tests := []struct {
		name  string
		input CreateInput
	}{
		{
			name:  "empty room name",
			input: CreateInput{Name: "   ", OwnerID: "owner_1", OwnerName: "Alice"},
		},
		{
			name:  "room name too long",
			input: CreateInput{Name: strings.Repeat("房", maxRoomNameRunes+1), OwnerID: "owner_1", OwnerName: "Alice"},
		},
		{
			name:  "capacity below minimum",
			input: CreateInput{Name: "room", MaxPlayers: 1, OwnerID: "owner_1", OwnerName: "Alice"},
		},
		{
			name:  "capacity above maximum",
			input: CreateInput{Name: "room", MaxPlayers: maxMaxPlayers + 1, OwnerID: "owner_1", OwnerName: "Alice"},
		},
		{
			name:  "invalid owner id",
			input: CreateInput{Name: "room", OwnerID: "owner 1", OwnerName: "Alice"},
		},
		{
			name:  "empty owner name",
			input: CreateInput{Name: "room", OwnerID: "owner_1", OwnerName: " "},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService()
			if _, err := svc.Create(tt.input); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("Create() error = %v, want ErrInvalidInput", err)
			}
			if svc.Count() != 0 {
				t.Errorf("Count() = %d, want 0 after rejected create", svc.Count())
			}
		})
	}
}

func TestJoinRoomAndCapacity(t *testing.T) {
	svc := NewService()
	created := createRoom(t, svc, 2)

	joined, err := svc.Join(created.ID, "player_2", "Bob")
	if err != nil {
		t.Fatalf("Join() error = %v", err)
	}
	if joined.PlayerCount != 2 {
		t.Fatalf("PlayerCount = %d, want 2", joined.PlayerCount)
	}
	if joined.Players[1].ID != "player_2" || joined.Players[1].Name != "Bob" {
		t.Errorf("second player = %+v, want player_2/Bob", joined.Players[1])
	}

	_, err = svc.Join(created.ID, "player_3", "Carol")
	if !errors.Is(err, ErrRoomFull) {
		t.Fatalf("Join() on full room error = %v, want ErrRoomFull", err)
	}

	got, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.PlayerCount != 2 {
		t.Errorf("PlayerCount after rejected join = %d, want 2", got.PlayerCount)
	}
}

func TestJoinRoomRejectsDuplicatePlayer(t *testing.T) {
	svc := NewService()
	created := createRoom(t, svc, 3)

	_, err := svc.Join(created.ID, "owner_1", "Alice Again")
	if !errors.Is(err, ErrPlayerAlreadyJoined) {
		t.Fatalf("duplicate Join() error = %v, want ErrPlayerAlreadyJoined", err)
	}

	got, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.PlayerCount != 1 {
		t.Errorf("PlayerCount = %d, want 1", got.PlayerCount)
	}
}

func TestJoinMissingRoom(t *testing.T) {
	svc := NewService()
	if _, err := svc.Join("room_missing", "player_2", "Bob"); !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("Join() error = %v, want ErrRoomNotFound", err)
	}
}

// TestConcurrentJoinCannotOverfill is the key concurrency test: many players
// race for a small number of slots, and exactly capacity-1 joins may succeed.
func TestConcurrentJoinCannotOverfill(t *testing.T) {
	svc := NewService()
	created := createRoom(t, svc, 5)

	const attempts = 100
	start := make(chan struct{})
	errs := make(chan error, attempts)
	var wg sync.WaitGroup

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := svc.Join(created.ID, fmt.Sprintf("player_%03d", i), fmt.Sprintf("Player %d", i))
			errs <- err
		}(i)
	}

	close(start)
	wg.Wait()
	close(errs)

	successes, full := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrRoomFull):
			full++
		default:
			t.Errorf("unexpected Join() error: %v", err)
		}
	}

	if successes != 4 {
		t.Errorf("successful joins = %d, want 4", successes)
	}
	if full != attempts-4 {
		t.Errorf("rejected full joins = %d, want %d", full, attempts-4)
	}

	got, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.PlayerCount != got.MaxPlayers {
		t.Errorf("PlayerCount = %d, want MaxPlayers = %d", got.PlayerCount, got.MaxPlayers)
	}

	seen := make(map[string]bool, len(got.Players))
	for _, p := range got.Players {
		if seen[p.ID] {
			t.Errorf("duplicate player %q in room", p.ID)
		}
		seen[p.ID] = true
	}
}

func TestLeaveRoomAndTransferOwnership(t *testing.T) {
	svc := NewService()
	created := createRoom(t, svc, 3)
	for _, p := range []struct{ id, name string }{
		{"player_2", "Bob"},
		{"player_3", "Carol"},
	} {
		if _, err := svc.Join(created.ID, p.id, p.name); err != nil {
			t.Fatalf("Join(%s) error = %v", p.id, err)
		}
	}

	result, err := svc.Leave(created.ID, "owner_1")
	if err != nil {
		t.Fatalf("Leave(owner) error = %v", err)
	}
	if result.Dissolved || result.Room == nil {
		t.Fatal("room dissolved unexpectedly")
	}
	if result.Room.OwnerID != "player_2" {
		t.Errorf("OwnerID = %q, want player_2", result.Room.OwnerID)
	}
	if result.Room.PlayerCount != 2 {
		t.Errorf("PlayerCount = %d, want 2", result.Room.PlayerCount)
	}

	result, err = svc.Leave(created.ID, "player_2")
	if err != nil {
		t.Fatalf("Leave(player_2) error = %v", err)
	}
	if result.Room == nil || result.Room.OwnerID != "player_3" {
		t.Errorf("owner after second leave = %+v, want player_3", result.Room)
	}
}

func TestLastPlayerLeaveDissolvesRoom(t *testing.T) {
	svc := NewService()
	created := createRoom(t, svc, 2)

	result, err := svc.Leave(created.ID, "owner_1")
	if err != nil {
		t.Fatalf("Leave() error = %v", err)
	}
	if !result.Dissolved || result.Room != nil {
		t.Fatalf("Leave() result = %+v, want dissolved with nil room", result)
	}
	if svc.Count() != 0 {
		t.Errorf("Count() = %d, want 0", svc.Count())
	}
	if _, err := svc.Get(created.ID); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("Get() error = %v, want ErrRoomNotFound", err)
	}
}

func TestLeaveErrors(t *testing.T) {
	svc := NewService()
	created := createRoom(t, svc, 2)

	if _, err := svc.Leave(created.ID, "player_missing"); !errors.Is(err, ErrPlayerNotInRoom) {
		t.Fatalf("Leave(non-member) error = %v, want ErrPlayerNotInRoom", err)
	}
	if _, err := svc.Leave("room_missing", "owner_1"); !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("Leave(missing room) error = %v, want ErrRoomNotFound", err)
	}
}

func TestRoomsAreIsolated(t *testing.T) {
	svc := NewService()
	first := createRoom(t, svc, 2)

	second, err := svc.Create(CreateInput{
		Name:       "另一个房间",
		MaxPlayers: 2,
		OwnerID:    "other_owner",
		OwnerName:  "Dave",
	})
	if err != nil {
		t.Fatalf("Create(second) error = %v", err)
	}

	if _, err := svc.Join(first.ID, "player_2", "Bob"); err != nil {
		t.Fatalf("Join(first) error = %v", err)
	}
	if _, err := svc.Join(first.ID, "player_3", "Carol"); !errors.Is(err, ErrRoomFull) {
		t.Fatalf("Join(full first) error = %v, want ErrRoomFull", err)
	}

	gotSecond, err := svc.Get(second.ID)
	if err != nil {
		t.Fatalf("Get(second) error = %v", err)
	}
	if gotSecond.PlayerCount != 1 {
		t.Errorf("second room PlayerCount = %d, want 1", gotSecond.PlayerCount)
	}
}
