package postgres

import (
	"reflect"
	"testing"
)

func TestBlobCacheKeepsTheMostRecentlyUsedBytes(t *testing.T) {
	c := newBlobCache(10)
	has := func() []string {
		got := []string{}
		for _, id := range []string{"a", "b", "c", "huge"} {
			if _, ok := c.byID[id]; ok {
				got = append(got, id)
			}
		}
		return got
	}
	c.put("a", make([]byte, 4))
	c.put("b", make([]byte, 4))
	c.get("a")
	c.put("a", make([]byte, 4))     // already there
	c.put("huge", make([]byte, 11)) // never fits
	c.put("c", make([]byte, 4))     // b was used longest ago
	if got := has(); !reflect.DeepEqual(got, []string{"a", "c"}) || c.size != 8 {
		t.Errorf("kept %v with %d bytes, want a and c with 8", got, c.size)
	}
}
