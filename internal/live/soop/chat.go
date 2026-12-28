package soop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"douyin/internal/live"
)

const chatHeaderSize = 50

func chatPacket(service int, fields ...string) []byte {
	body := []byte{0x0c}
	for _, field := range fields {
		body = append(body, field...)
		body = append(body, 0x0c)
	}
	header := []byte{0x1e, 0x09}
	header = append(header, fmt.Sprintf("%04d%06d00%s", service, len(body), "00000000-0000-0000-0000-000000000000")...)
	return append(header, body...)
}

func parseChatPacket(data []byte) (int, []string, bool) {
	if len(data) < chatHeaderSize || data[0] != 0x1e || data[1] != 0x09 {
		return 0, nil, false
	}
	service, err := strconv.Atoi(string(data[2:6]))
	if err != nil {
		return 0, nil, false
	}
	length, err := strconv.Atoi(string(data[6:12]))
	if err != nil || length < 0 || len(data) < chatHeaderSize+length {
		return 0, nil, false
	}
	body := string(data[chatHeaderSize : chatHeaderSize+length])
	parts := strings.Split(body, string([]byte{0x0c}))
	if len(parts) > 0 && parts[0] == "" {
		parts = parts[1:]
	}
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return service, parts, true
}

func chatMessage(fields []string, at time.Time) (live.DanmakuMsg, bool) {
	if len(fields) < 6 {
		return live.DanmakuMsg{}, false
	}
	text := strings.TrimSpace(strings.ReplaceAll(fields[0], "\r", ""))
	if text == "" {
		return live.DanmakuMsg{}, false
	}
	color := uint32(0)
	if n, err := strconv.ParseUint(fields[2], 10, 32); err == nil {
		color = uint32(n)
	}
	user := strings.TrimSpace(fields[5])
	if user == "" {
		user = strings.TrimSpace(fields[1])
	}
	return live.DanmakuMsg{Platform: live.PlatformSOOP, ID: fields[1], User: user, Text: text, Color: color, At: at}, true
}

func (c *Client) chatSession(ctx context.Context, data playerData, roomID string, onMsg func(live.DanmakuMsg)) (bool, error) {
	port := data.ChannelPort + 1
	wsURL := c.ChatURL
	if strings.Contains(wsURL, "%s") {
		wsURL = fmt.Sprintf(wsURL, data.ChannelDomain, port, normalizeID(roomID))
	}
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPClient:   &http.Client{Transport: c.hc.Transport},
		Subprotocols: []string{"chat"},
		HTTPHeader:   http.Header{"Origin": {originURL}, "User-Agent": {live.DesktopUA}},
	})
	cancel()
	if err != nil {
		return false, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	write := func(packet []byte) error {
		wctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		return conn.Write(wctx, websocket.MessageBinary, packet)
	}
	if err := write(chatPacket(1, "", "", "16")); err != nil {
		return false, err
	}
	got := false
	for {
		_, packet, err := conn.Read(ctx)
		if err != nil {
			return got, err
		}
		service, fields, ok := parseChatPacket(packet)
		if !ok {
			continue
		}
		switch service {
		case 0:
			if err := write(chatPacket(0)); err != nil {
				return got, err
			}
		case 1:
			if err := write(chatPacket(2, strconv.FormatInt(data.ChatNo, 10), "", "0", "", "")); err != nil {
				return got, err
			}
			got = true
			live.NotifyDanmakuStatus(ctx, true, nil)
		case 5:
			if msg, ok := chatMessage(fields, time.Now()); ok && onMsg != nil {
				onMsg(msg)
			}
		}
	}
}

func (c *Client) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	id := normalizeID(roomID)
	if !validID(id) {
		return ErrRoomNotFound
	}
	attempt := 0
	for ctx.Err() == nil {
		data, err := c.playerView(ctx, id, 0, "live")
		if err == nil && !data.IsBroadcasting {
			err = errors.New("soop: room is offline")
		}
		got := false
		if err == nil {
			got, err = c.chatSession(ctx, data, id, onMsg)
		}
		if ctx.Err() != nil {
			break
		}
		live.NotifyDanmakuStatus(ctx, false, err)
		if got {
			attempt = 0
		}
		delay := c.backoffBase * time.Duration(1<<min(attempt, 4))
		attempt++
		t := time.NewTimer(min(delay, 30*time.Second))
		select {
		case <-ctx.Done():
			t.Stop()
		case <-t.C:
		}
	}
	return ctx.Err()
}
