// Fixture: SUB002 (go, channels, sync).
package sub002

import "sync"

func Run() int {
	var mu sync.Mutex
	mu.Lock()
	defer mu.Unlock()
	ch := make(chan int, 1)
	go func() { ch <- 1 }()
	return <-ch
}
