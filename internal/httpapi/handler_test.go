package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"game-room-server/internal/room"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type apiPlayer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type apiRoom struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	MaxPlayers  int         `json:"maxPlayers"`
	PlayerCount int         `json:"playerCount"`
	OwnerID     string      `json:"ownerId"`
	Players     []apiPlayer `json:"players"`
}

type roomEnvelope struct {
	Room apiRoom `json:"room"`
}

type leaveEnvelope struct {
	Room      *apiRoom `json:"room"`
	Dissolved bool     `json:"dissolved"`
}

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func performJSON(t *testing.T, engine *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var payload bytes.Buffer
	if raw, ok := body.(string); ok {
		payload.WriteString(raw)
	} else if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}

	req := httptest.NewRequest(method, path, &payload)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func decodeResponse[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var dst T
	if err := json.Unmarshal(rec.Body.Bytes(), &dst); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return dst
}

func TestRoomHTTPFlow(t *testing.T) {
	svc := room.NewService()
	engine := NewRouter(svc)

	// Create room with the owner as the first player.
	rec := performJSON(t, engine, http.MethodPost, "/api/v1/rooms", map[string]any{
		"name":       "周末开黑房",
		"maxPlayers": 2,
		"ownerId":    "player_1",
		"ownerName":  "Alice",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}
	created := decodeResponse[roomEnvelope](t, rec)
	if created.Room.ID == "" {
		t.Fatal("created room ID is empty")
	}
	if created.Room.PlayerCount != 1 || created.Room.OwnerID != "player_1" {
		t.Fatalf("created room = %+v", created.Room)
	}
	roomID := created.Room.ID

	// Read it back.
	rec = performJSON(t, engine, http.MethodGet, "/api/v1/rooms/"+roomID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Second player joins.
	rec = performJSON(t, engine, http.MethodPost, "/api/v1/rooms/"+roomID+"/join", map[string]any{
		"playerId":   "player_2",
		"playerName": "Bob",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("join status = %d, body = %s", rec.Code, rec.Body.String())
	}
	joined := decodeResponse[roomEnvelope](t, rec)
	if joined.Room.PlayerCount != 2 {
		t.Fatalf("player count after join = %d, want 2", joined.Room.PlayerCount)
	}

	// Third player is rejected because the room is full.
	rec = performJSON(t, engine, http.MethodPost, "/api/v1/rooms/"+roomID+"/join", map[string]any{
		"playerId":   "player_3",
		"playerName": "Carol",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("full join status = %d, body = %s", rec.Code, rec.Body.String())
	}
	fullErr := decodeResponse[errorEnvelope](t, rec)
	if fullErr.Error.Code != "ROOM_FULL" {
		t.Errorf("full join code = %q, want ROOM_FULL", fullErr.Error.Code)
	}

	// Duplicate joins are rejected instead of silently duplicating members.
	rec = performJSON(t, engine, http.MethodPost, "/api/v1/rooms/"+roomID+"/join", map[string]any{
		"playerId":   "player_2",
		"playerName": "Bob",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate join status = %d, body = %s", rec.Code, rec.Body.String())
	}
	duplicateErr := decodeResponse[errorEnvelope](t, rec)
	if duplicateErr.Error.Code != "PLAYER_ALREADY_JOINED" {
		t.Errorf("duplicate join code = %q, want PLAYER_ALREADY_JOINED", duplicateErr.Error.Code)
	}

	// The owner leaves and ownership moves to Bob.
	rec = performJSON(t, engine, http.MethodPost, "/api/v1/rooms/"+roomID+"/leave", map[string]any{
		"playerId": "player_1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("owner leave status = %d, body = %s", rec.Code, rec.Body.String())
	}
	left := decodeResponse[leaveEnvelope](t, rec)
	if left.Dissolved || left.Room == nil {
		t.Fatalf("owner leave = %+v, want surviving room", left)
	}
	if left.Room.OwnerID != "player_2" || left.Room.PlayerCount != 1 {
		t.Errorf("room after owner leave = %+v", left.Room)
	}

	// The last player leaves, dissolving the room.
	rec = performJSON(t, engine, http.MethodPost, "/api/v1/rooms/"+roomID+"/leave", map[string]any{
		"playerId": "player_2",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("last leave status = %d, body = %s", rec.Code, rec.Body.String())
	}
	dissolved := decodeResponse[leaveEnvelope](t, rec)
	if !dissolved.Dissolved || dissolved.Room != nil {
		t.Errorf("last leave = %+v, want dissolved room", dissolved)
	}
	if svc.Count() != 0 {
		t.Errorf("service room count = %d, want 0", svc.Count())
	}

	rec = performJSON(t, engine, http.MethodGet, "/api/v1/rooms/"+roomID, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get dissolved room status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPValidationAndErrorMapping(t *testing.T) {
	svc := room.NewService()
	engine := NewRouter(svc)

	tests := []struct {
		name       string
		method     string
		path       string
		body       any
		wantStatus int
		wantCode   string
	}{
		{
			name:       "malformed JSON",
			method:     http.MethodPost,
			path:       "/api/v1/rooms",
			body:       "{",
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
		},
		{
			name:       "invalid capacity",
			method:     http.MethodPost,
			path:       "/api/v1/rooms",
			body:       map[string]any{"name": "room", "maxPlayers": 1, "ownerId": "owner_1", "ownerName": "Alice"},
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
		},
		{
			name:       "missing room",
			method:     http.MethodGet,
			path:       "/api/v1/rooms/room_missing",
			wantStatus: http.StatusNotFound,
			wantCode:   "ROOM_NOT_FOUND",
		},
		{
			name:       "leave non-member",
			method:     http.MethodPost,
			path:       "/api/v1/rooms/room_missing/leave",
			body:       map[string]any{"playerId": "player_1"},
			wantStatus: http.StatusNotFound,
			wantCode:   "ROOM_NOT_FOUND",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := performJSON(t, engine, tt.method, tt.path, tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			got := decodeResponse[errorEnvelope](t, rec)
			if got.Error.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", got.Error.Code, tt.wantCode)
			}
			if got.Error.Message == "" {
				t.Error("error message is empty")
			}
		})
	}
}

func TestHealthAndRouting(t *testing.T) {
	engine := NewRouter(room.NewService())

	rec := performJSON(t, engine, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = performJSON(t, engine, http.MethodGet, "/not-a-route", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route status = %d, want 404", rec.Code)
	}
	unknown := decodeResponse[errorEnvelope](t, rec)
	if unknown.Error.Code != "NOT_FOUND" {
		t.Errorf("unknown route code = %q, want NOT_FOUND", unknown.Error.Code)
	}

	rec = performJSON(t, engine, http.MethodPost, "/healthz", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d, want 405; body = %s", rec.Code, rec.Body.String())
	}
}

func TestEmbeddedFrontend(t *testing.T) {
	engine := NewRouter(room.NewService())

	tests := []struct {
		name        string
		path        string
		contentType string
		contains    string
	}{
		{
			name:        "index page",
			path:        "/",
			contentType: "text/html; charset=utf-8",
			contains:    `id="createForm"`,
		},
		{
			name:        "javascript",
			path:        "/assets/app.js",
			contentType: "text/javascript; charset=utf-8",
			contains:    "/api/v1/rooms",
		},
		{
			name:        "styles",
			path:        "/assets/styles.css",
			contentType: "text/css; charset=utf-8",
			contains:    "--accent:",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := performJSON(t, engine, http.MethodGet, tt.path, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Content-Type"); got != tt.contentType {
				t.Errorf("Content-Type = %q, want %q", got, tt.contentType)
			}
			if !strings.Contains(rec.Body.String(), tt.contains) {
				t.Errorf("body does not contain %q", tt.contains)
			}
			if rec.Header().Get("Content-Security-Policy") == "" {
				t.Error("Content-Security-Policy header is missing")
			}
		})
	}

	rec := performJSON(t, engine, http.MethodGet, "/assets/missing.js", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown asset status = %d, want 404", rec.Code)
	}
}
