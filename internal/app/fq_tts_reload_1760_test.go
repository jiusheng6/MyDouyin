package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"douyin/internal/fq"
	"douyin/internal/fq/tts"
)

// #1760: MyDouyin crashed as 番茄听书 went on to the next chapter. What the
// engine said of the chapter it had left, far down it, came while the next one
// loaded and had no paragraphs yet.
func TestFQTTSWhileChapterLoads1760(t *testing.T) {
	const bookID, ch1ID, ch2ID = "7300000000000001760", "7300000000000017601", "7300000000000017602"
	for _, tc := range []struct {
		name string
		open func(a *app)
		// The chapter's own reading goes on as it loads again; the one left has nothing more to say.
		item string
		para int
	}{
		{"next chapter", func(a *app) { a.fqTTSStepChapter(ch2ID, 2) }, "", 0},
		{"same chapter again", func(a *app) {
			a.fqOpenChapterAt(fq.BuiltinSourceID, bookID, ch1ID, 1, -1, false, true)
		}, ch1ID, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var read atomic.Bool // chapter 1 is open: from then on chapters wait for hold
			hold := make(chan struct{})
			release := sync.OnceFunc(func() { close(hold) })
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if read.Load() || r.URL.Path == "/reader/"+ch2ID {
					select {
					case <-hold:
					case <-r.Context().Done():
						return
					}
				}
				switch r.URL.Path {
				case "/reader/" + ch1ID:
					fmt.Fprint(w, fqReaderHTMLChapter(bookID, ch1ID, "长夜行", "墨客", "第一章", "", ch2ID, makeFQParagraphs(24, "甲"), nil))
				case "/reader/" + ch2ID:
					fmt.Fprint(w, fqReaderHTMLChapter(bookID, ch2ID, "长夜行", "墨客", "第二章", ch1ID, "", makeFQParagraphs(24, "乙"), nil))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			defer release()
			a, tt := newFQTestApp(t, srv)
			defer a.fqTTSStop()
			installStubTTS(a, &stubTTSProvider{id: tts.ProviderSystem}, nil)
			a.switchMode(modeFanqie)
			a.fqOpenChapter(fq.BuiltinSourceID, bookID, ch1ID, 1)
			rd := &a.fq.reader
			waitFQ(t, a, tt, func() bool { return rd.chapter != nil }, "chapter 1")
			a.fqTTSStartFromReader(10)
			waitFQ(t, a, tt, func() bool { return a.fq.tts.state.Playing && a.fq.tts.state.ParaIdx == 10 }, "read paragraph 11")

			read.Store(true)
			tc.open(a)
			for len(a.posted) > 0 {
				(<-a.posted)()
			}
			tt.Frame()
			if rd.chapter != nil || len(rd.trimmedParas) != 0 {
				t.Fatal("the chapter is not loading")
			}
			if st := a.fq.tts.state; st.ItemID != tc.item || st.ParaIdx != tc.para {
				t.Fatalf("while it loads 听书 is at paragraph %d of %q, want %d of %q", st.ParaIdx, st.ItemID, tc.para, tc.item)
			}
			if _, ok := a.mediaSession(); !ok {
				t.Fatal("the system's media controls lost 听书 while it loads")
			}

			release()
			waitFQ(t, a, tt, func() bool { return rd.chapter != nil && a.fq.tts.state.Playing }, "read on")
			if st := a.fq.tts.state; st.ItemID != rd.itemID || st.ParaIdx != tc.para {
				t.Fatalf("reads on from paragraph %d of %q", st.ParaIdx, st.ItemID)
			}
		})
	}
}
