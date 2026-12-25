package core

import (
	"context"
	"sync"
)

// one slot per key, held by whoever is downloading it
var queueLock sync.Map

func queueSlot(key string) chan struct{} {
	value, _ := queueLock.LoadOrStore(key, make(chan struct{}, 1))
	return value.(chan struct{})
}

// waits for its turn. false when the context ends
// first: there is nothing to release then
func acquireQueue(ctx context.Context, key string) bool {
	select {
	case queueSlot(key) <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func releaseQueue(key string) {
	<-queueSlot(key)
}
