package kick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"douyin/internal/live"
)

type authEnvelope struct {
	Data struct {
		Token string `json:"token"`
	} `json:"data"`
}

type connectionEnvelope struct {
	Data struct {
		Connections []struct {
			Credentials struct {
				URL string `json:"url"`
			} `json:"credentials"`
		} `json:"connections"`
	} `json:"data"`
}

type centrifugoConnect struct {
	Connect *json.RawMessage `json:"connect"`
}

type centrifugoPush struct {
	Push *struct {
		Pub struct {
			Data struct {
				Event string `json:"event"`
				Data  string `json:"data"`
			} `json:"data"`
		} `json:"pub"`
	} `json:"push"`
}

type chatMessage struct {
	ID        string `json:"id"`
	Content   string `json:"content"`
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
	Sender    struct {
		Username string `json:"username"`
		Identity struct {
			Color string `json:"color"`
		} `json:"identity"`
	} `json:"sender"`
}

func parseColor(raw string) uint32 {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(raw) != 6 {
		return 0
	}
	n, err := strconv.ParseUint(raw, 16, 32)
	if err != nil {
		return 0
	}
	return uint32(n)
}

func parseChatMessage(raw string) (live.DanmakuMsg, bool) {
	var msg chatMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil || msg.Type != "message" || strings.TrimSpace(msg.Content) == "" {
		return live.DanmakuMsg{}, false
	}
	at, err := time.Parse(time.RFC3339, msg.CreatedAt)
	if err != nil {
		at = time.Now()
	}
	return live.DanmakuMsg{
		ID:       msg.ID,
		Platform: live.PlatformKick,
		User:     msg.Sender.Username,
		Text:     msg.Content,
		Color:    parseColor(msg.Sender.Identity.Color),
		At:       at,
	}, true
}

func clientID() string {
	return strconv.FormatInt(time.Now().UnixNano(), 10)
}

func (c *Client) chatURL(ctx context.Context, chatroomID int64) (string, string, error) {
	id := clientID()
	var auth authEnvelope
	authURL := strings.TrimRight(c.WebURL, "/") + "/api/v1/realtime/auth/connection"
	if err := c.postJSON(ctx, authURL, map[string]string{"client_id": id}, &auth); err != nil {
		return "", "", err
	}
	if auth.Data.Token == "" {
		return "", "", errors.New("kick: realtime auth returned no token")
	}
	var connection connectionEnvelope
	connectionURL := strings.TrimRight(c.WebURL, "/") + "/api/v1/realtime/channels/" + strconv.FormatInt(chatroomID, 10) + "/chat/connection"
	payload := map[string]any{
		"client":       map[string]string{"id": id, "type": "web"},
		"capabilities": map[string]any{"accepted_providers": []map[string]string{{"provider": "pusher"}, {"provider": "centrifugo"}}},
	}
	if err := c.postJSON(ctx, connectionURL, payload, &connection); err != nil {
		return "", "", err
	}
	if len(connection.Data.Connections) == 0 || connection.Data.Connections[0].Credentials.URL == "" {
		return "", "", errors.New("kick: realtime connection returned no WebSocket URL")
	}
	return auth.Data.Token, connection.Data.Connections[0].Credentials.URL, nil
}

func (c *Client) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	ch, err := c.channel(ctx, roomID)
	if err != nil {
		return err
	}
	if ch.Chatroom == nil || ch.Chatroom.ID <= 0 {
		return live.ErrChatUnavailable
	}
	attempt := 0
	for ctx.Err() == nil {
		got, err := c.chatSession(ctx, ch.Chatroom.ID, onMsg)
		if ctx.Err() != nil {
			break
		}
		live.NotifyDanmakuStatus(ctx, false, err)
		if got {
			attempt = 0
		}
		attempt++
		delay := time.Duration(attempt) * time.Second
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
		case <-t.C:
		}
	}
	return ctx.Err()
}

func (c *Client) chatSession(ctx context.Context, chatroomID int64, onMsg func(live.DanmakuMsg)) (bool, error) {
	token, wsURL, err := c.chatURL(ctx, chatroomID)
	if err != nil {
		return false, err
	}
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, _, err := c.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: c.hc.Transport},
		HTTPHeader: http.Header{"Origin": {"https://kick.com"}, "User-Agent": {live.DesktopUA}},
	})
	cancel()
	if err != nil {
		return false, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	write := func(value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		writeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		return conn.Write(writeCtx, websocket.MessageText, data)
	}
	if err := write(map[string]any{"id": 1, "connect": map[string]string{"token": token, "name": "mydouyin"}}); err != nil {
		return false, err
	}
	connected := false
	for !connected {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return false, err
		}
		if string(data) == "{}" {
			if err := write(map[string]any{}); err != nil {
				return false, err
			}
			continue
		}
		var envelope centrifugoConnect
		if json.Unmarshal(data, &envelope) == nil && envelope.Connect != nil {
			connected = true
		}
	}
	if err := write(map[string]any{"id": 2, "subscribe": map[string]string{"channel": "chatrooms." + strconv.FormatInt(chatroomID, 10) + ".v2"}}); err != nil {
		return false, err
	}
	got := false
	live.NotifyDanmakuStatus(ctx, true, nil)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return got, err
		}
		if string(data) == "{}" {
			if err := write(map[string]any{}); err != nil {
				return got, err
			}
			continue
		}
		var envelope centrifugoPush
		if json.Unmarshal(data, &envelope) != nil || envelope.Push == nil {
			continue
		}
		pub := envelope.Push.Pub.Data
		if pub.Event != `App\Events\ChatMessageEvent` {
			continue
		}
		msg, ok := parseChatMessage(pub.Data)
		if !ok {
			continue
		}
		got = true
		if onMsg != nil {
			onMsg(msg)
		}
	}
}
