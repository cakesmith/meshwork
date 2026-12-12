package script

import (
	"context"
	"errors"
	"github.com/cakesmith/meshwork/meshwork"
	"sync/atomic"
	"testing"
	"time"
)

func TestBoundedRetry(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		attempts, fail, want int
		cancel               bool
	}{
		{"disabled", 0, 2, 1, false}, {"recover", 3, 2, 3, false}, {"exhaust", 3, 4, 3, false}, {"cancel", 3, 4, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, e := CompileFile(writeScript(t, t.TempDir(), "retry", "?text -> trim -> !result"), testCatalog())
			if e != nil {
				t.Fatal(e)
			}
			var calls atomic.Int32
			r, e := plan.Graph.Instantiate(map[string]meshwork.Compute{"trim": func(_ context.Context, in map[string]meshwork.Token) (map[string]meshwork.Token, error) {
				if calls.Add(1) <= int32(tc.fail) {
					return nil, errors.New("temporary")
				}
				return map[string]meshwork.Token{"result": in["text"]}, nil
			}})
			if e != nil {
				t.Fatal(e)
			}
			v, _ := meshwork.NewToken("Text", "a")
			if e = r.Put("/script/text", v); e != nil {
				t.Fatal(e)
			}
			s := NewSession(plan, r, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.Retry = map[string]RetryPolicy{plan.Graph.Transitions[0].Name: {tc.attempts, time.Millisecond, func(error) bool { return true }}}
			s.OnRetry = func(_ string, n int, d time.Duration) {
				if d != time.Millisecond<<(n-2) {
					t.Error(d)
				}
				if tc.cancel {
					cancel()
				}
			}
			_, err := s.Advance(ctx)
			if int(calls.Load()) != tc.want || s.Complete() != (tc.want > tc.fail) || (err == nil) != s.Complete() {
				t.Fatal(calls.Load(), err)
			}
			if tc.cancel && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if !s.Complete() {
				s.Advance(ctx)
				if _, ok := r.Token("/script/text"); !ok || int(calls.Load()) != tc.want {
					t.Fatal("lost input or unbounded retry")
				}
			}
		})
	}
}
