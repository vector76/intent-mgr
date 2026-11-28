package hub

import "sync"

// broker fans events out to the UI's server-sent-event streams.
type broker struct {
	mu   sync.Mutex
	subs map[chan [2]string]string // channel -> topic prefix it wants
}

func newBroker() *broker { return &broker{subs: map[chan [2]string]string{}} }

func (b *broker) subscribe(topic string) chan [2]string {
	ch := make(chan [2]string, 256)
	b.mu.Lock()
	b.subs[ch] = topic
	b.mu.Unlock()
	return ch
}

func (b *broker) unsubscribe(ch chan [2]string) {
	b.mu.Lock()
	delete(b.subs, ch)
	b.mu.Unlock()
}

// publish never blocks: a slow subscriber misses events (the UI reloads on "changed").
func (b *broker) publish(topic, data string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch, want := range b.subs {
		if want == topic {
			select {
			case ch <- [2]string{topic, data}:
			default:
			}
		}
	}
}
