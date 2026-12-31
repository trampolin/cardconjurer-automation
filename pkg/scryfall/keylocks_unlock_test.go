package scryfall

import (
	"context"
	"testing"
	"time"
)

// A second call of the unlock func must not release the key again: it would steal the
// token of the next holder and drive the refcount negative.
func TestKeyLocksUnlockIdempotent(t *testing.T) {
	var k keyLocks
	unlock1, err := k.lock(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	unlock1()

	unlock2, err := k.lock(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	unlock1() // stale second call: must do nothing

	// The key is still held by unlock2, so a third locker must wait.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if unlock3, err := k.lock(ctx, "a"); err == nil {
		unlock3()
		t.Fatal("second unlock call released the lock of the current holder")
	}

	unlock2()
	unlock2()
	if k.size() != 0 {
		t.Errorf("leftover entries: %d", k.size())
	}
}
