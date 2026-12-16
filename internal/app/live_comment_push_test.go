package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"douyin/internal/dy"
)

func TestLiveCommentReadersDoNotDrainEachOther(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires node for the isolated socket")
	}
	const script = `
const assert = require("node:assert/strict");
const location = {origin:"https://live.douyin.com"};
const window = {WebSocket: class extends EventTarget { constructor(url) {super();this.url=url;} }};
` + liveWriteBridge + `
const s = new window.WebSocket("wss://example.douyin.com/webcast/im/push/v2/?room_id=123");
s.dispatchEvent(new Event("open"));
assert.ok(window.myDouyinSameRoom("123"));
assert.equal(window.myDouyinSameRoom("124"),false);
async function push(n) {
  s.dispatchEvent(Object.assign(new Event("message"),{data:new Uint8Array([n]).buffer}));
  await Promise.resolve();
}
(async()=>{
  await push(0);
  assert.deepEqual(window.myDouyinLive().frames,[]);
  window.myDouyinWatchComment();
  await push(1);
  const a=window.myDouyinLive();
  assert.deepEqual(a.frames,["AQ=="]);
  await push(2);
  assert.deepEqual(window.myDouyinLive(a.seq).frames,["Ag=="]);
  window.myDouyinWatchComment();
  await push(3);
  window.myDouyinLive(a.seq);
  const b=window.myDouyinLive();
  assert.deepEqual(b.frames,["Aw=="]);
  assert.deepEqual(window.myDouyinLive(b.seq).frames,[]);
})().catch(err=>{console.error(err);process.exitCode=1});
`
	cmd := exec.CommandContext(t.Context(), node, "-")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated push bridge: %v %s", err, out)
	}
}

func TestLiveCommentAcknowledgesAlreadyEvictedPush(t *testing.T) {
	a, chat, s, msg := commentPushFixture()
	chat.seen = map[uint64]bool{msg.ID: true}
	a.addLiveMessages(chat, s, []dy.LiveMessage{msg}, time.Now())
	if !chat.submission.exact || len(chat.messages) != 0 || len(s.danmaku) != 0 {
		t.Fatal("a duplicate may confirm a receipt but must not be rendered twice")
	}
}

// Build an actual binary push frame. The envelope ID deliberately differs
// from Common.msg_id and neither the receipt ID nor the UID fits in JS numbers.
func commentPushFrame(t *testing.T, msg dy.LiveMessage) []byte {
	t.Helper()
	number := func(field, value uint64) []byte {
		return binary.AppendUvarint(binary.AppendUvarint(nil, field<<3), value)
	}
	data := func(field uint64, value []byte) []byte {
		key := binary.AppendUvarint(nil, field<<3|2)
		return append(binary.AppendUvarint(key, uint64(len(value))), value...)
	}
	user := append(number(1, msg.UserID), data(3, []byte(msg.User))...)
	payload := data(1, number(2, msg.ID))
	kind := "WebcastChatMessage"
	switch {
	case msg.GiftCount != 0:
		kind = "WebcastGiftMessage"
		payload = append(payload, number(6, msg.GiftCount)...)
		payload = append(payload, data(7, user)...)
		payload = append(payload, data(15, data(16, []byte(msg.Text)))...)
	case msg.Lottery.ID != 0:
		kind = "WebcastLotteryEventNewMessage"
		payload = append(payload, number(2, msg.Lottery.ID)...)
	default:
		payload = append(payload, data(2, user)...)
		payload = append(payload, data(3, []byte(msg.Text))...)
	}
	envelope := append(data(1, []byte(kind)), data(2, payload)...)
	envelope = append(envelope, number(3, msg.ID+1)...)
	var batch bytes.Buffer
	gz := gzip.NewWriter(&batch)
	if _, err := gz.Write(data(1, envelope)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return data(8, batch.Bytes())
}

func commentPushJSON(t *testing.T, frames ...[]byte) string {
	t.Helper()
	// [][]byte serializes into the same base64 strings as the page bridge.
	b, err := json.Marshal(map[string]any{"opened": true, "last": time.Now().UnixMilli(), "frames": frames})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func commentPushFixture() (*app, *liveRoomView, *slot, dy.LiveMessage) {
	msg := dy.LiveMessage{ID: 7240000000000000017, UserID: 7240000000000000007, User: "观众甲", Text: "你好 👋"}
	now := time.Now()
	p := stub("直播", 1)
	s := p.list[0]
	s.v.Live = &dy.Live{WebRID: "123", RoomID: "456"}
	last := &liveCommentSubmission{id: msg.ID, uid: msg.UserID, text: msg.Text, started: now, finished: now}
	chat := &liveRoomView{room: s.v.Live, signedIn: true, started: now, submission: last}
	a := withRoots(&app{pages: []*page{p}, signedIn: true, liveChat: chat, posted: make(chan func(), 2)})
	a.me.UID = "7240000000000000007"
	return a, chat, s, msg
}

func TestReadLivePush(t *testing.T) {
	_, _, _, msg := commentPushFixture()
	raw := commentPushJSON(t, []byte{0xff}, commentPushFrame(t, msg))
	messages, connected := readLivePush(t.Context(), func(_ context.Context, js string) (any, error) {
		if !strings.Contains(js, "window.myDouyinLive") {
			t.Fatal("expected page push reader")
		}
		return raw, nil
	})
	if !connected || len(messages) != 1 || messages[0].ID != msg.ID || messages[0].UserID != msg.UserID ||
		messages[0].Text != msg.Text || messages[0].User != msg.User {
		t.Fatal("failed to decode a valid frame after a bad frame")
	}
	for _, invalid := range []any{nil, "null", `{"frames":["!"]}`, `{"opened":true,"last":1}`} {
		if rows, active := readLivePush(t.Context(), func(context.Context, string) (any, error) {
			return invalid, nil
		}); active || len(rows) != 0 {
			t.Fatal("invalid or stale bridge state appeared connected")
		}
	}
}

func TestLiveCommentPushDeduplicatesPoll(t *testing.T) {
	for _, pollFirst := range []bool{true, false} {
		t.Run(onOff(pollFirst, "poll first", "push first"), func(t *testing.T) {
			a, chat, s, msg := commentPushFixture()
			last := chat.submission
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			last.stop = stop
			other := msg
			other.ID-- // envelope ID equals the receipt but Common.msg_id does not
			raw := commentPushJSON(t, commentPushFrame(t, other), commentPushFrame(t, msg), commentPushFrame(t, msg))
			a.watchLiveComment(ctx, stop, chat, last, func(context.Context, string) (any, error) { return raw, nil })
			if len(a.posted) != 1 || len(chat.messages) != 0 || !last.echoed.IsZero() {
				t.Fatal("expected just one queued UI update")
			}
			push := <-a.posted
			poll := func() {
				msg.Badges = []dy.LiveBadge{{Kind: 1, Label: "荣誉 8"}}
				a.addLiveMessages(chat, s, []dy.LiveMessage{msg}, time.Now())
			}
			if pollFirst {
				poll()
				push()
			} else {
				push()
				if !last.exact || len(chat.messages) != 1 || chat.messages[0].ID != msg.ID {
					t.Fatal("exact push did not confirm the submission before polling")
				}
				poll()
			}
			if !last.exact || last.echoed.IsZero() || len(chat.messages) != 1 || len(s.danmaku) != 1 ||
				chat.messages[0].ID != msg.ID || len(chat.messages[0].Badges) != 1 || s.danmaku[0].Text != msg.Text {
				t.Fatal("duplicate comment, missing echo or lost poll badges")
			}
		})
	}
}

func TestLiveCommentPushRejectsUnrelatedFrames(t *testing.T) {
	for _, reason := range []string{"wrong ID", "wrong account", "missing sender", "unknown account", "gift", "lottery", "cancelled", "cancelled during read"} {
		t.Run(reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, chat, _, msg := commentPushFixture()
				ctx, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
				defer stop()
				switch reason {
				case "wrong ID":
					msg.ID--
				case "wrong account":
					msg.UserID++
				case "missing sender":
					msg.UserID = 0
				case "unknown account":
					chat.submission.uid = 0
				case "gift":
					msg.GiftCount = 1
				case "lottery":
					msg.Lottery.ID = 7
				case "cancelled":
					stop()
				}
				raw := commentPushJSON(t, commentPushFrame(t, msg))
				a.watchLiveComment(ctx, stop, chat, chat.submission, func(context.Context, string) (any, error) {
					if reason == "cancelled" {
						t.Fatal("cancelled reader evaluated the page")
					}
					if reason == "cancelled during read" {
						stop()
					}
					return raw, nil
				})
				if len(a.posted) != 0 || !chat.submission.echoed.IsZero() || len(chat.messages) != 0 {
					t.Fatal("unexpected push accepted as own comment")
				}
			})
		})
	}
}

func TestLiveCommentPushRechecksRoomAtDisplay(t *testing.T) {
	for _, change := range []string{"other chat", "other video", "new submission", "signed out", "guest room"} {
		t.Run(change, func(t *testing.T) {
			a, chat, s, msg := commentPushFixture()
			last := chat.submission
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			raw := commentPushJSON(t, commentPushFrame(t, msg))
			a.watchLiveComment(ctx, stop, chat, last, func(context.Context, string) (any, error) { return raw, nil })
			if len(a.posted) != 1 {
				t.Fatal("missing UI callback")
			}
			switch change {
			case "other chat":
				a.liveChat = &liveRoomView{room: chat.room, signedIn: true}
			case "other video":
				s.v.Live = &dy.Live{RoomID: "789"}
			case "new submission":
				chat.submission = &liveCommentSubmission{}
			case "signed out":
				a.signedIn = false
			case "guest room":
				chat.signedIn = false
			}
			(<-a.posted)()
			if len(chat.messages) != 0 || len(s.danmaku) != 0 || !last.echoed.IsZero() {
				t.Fatal("stale echo reached the room")
			}
		})
	}
}
