package live

import (
	"context"
	"testing"
	"testing/synctest"

	"go.orx.me/apps/butter/desktop/internal/chat"
)

// bad is a server whose answers the client has a bug with.
type bad struct {
	API
	conv   *chat.Conversation
	closed bool
}

func (b *bad) Read(context.Context, chat.Thread) (*chat.Conversation, error) { return b.conv, nil }
func (b *bad) Start(context.Context, chat.Thread, chat.Turn) (Events, error) { return b, nil }
func (b *bad) Next() (chat.Event, error)                                     { panic("bad answer") }
func (b *bad) Close() error                                                  { b.closed = true; return nil }

type watcher struct{ began, returned []chat.Turn }

func (*watcher) Changed(State)                   {}
func (*watcher) Found(chat.Turn)                 {}
func (*watcher) Ended(chat.End)                  {}
func (w *watcher) Began(t chat.Turn)             { w.began = append(w.began, t) }
func (w *watcher) Returned(t chat.Turn, _ error) { w.returned = append(w.returned, t) }

func TestAPanicGivesTheTurnBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api, w := &bad{}, &watcher{}
		s := New(api, chat.Thread{ID: "t"}, w)
		defer s.Close()
		s.Send(chat.Turn{RunID: "r", Text: "keep me"})
		synctest.Wait()
		// Nobody knows whether it ran.
		if len(w.began) != 0 || len(w.returned) != 1 || w.returned[0].Before == nil || !api.closed {
			t.Errorf("began %v, returned %v, closed %v", w.began, w.returned, api.closed)
		}
		if p := s.State().Phase; p != Idle {
			t.Errorf("phase %v", p)
		}
	})
}

func TestAPanicDoesNotKeepTheLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := Open(&bad{}, chat.Thread{ID: "t"}, &watcher{}) // reads no conversation at all
		defer s.Close()
		synctest.Wait()
		if st := s.State(); st.Phase != Idle || st.Err == nil {
			t.Errorf("%+v", st)
		}
	})
}
