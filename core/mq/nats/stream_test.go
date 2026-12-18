package nats_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/core/mq"
	mqnats "github.com/zhenhuasu/mgame/core/mq/nats"
)

func TestEnsureStreamConcurrentCreate(t *testing.T) {
	_, addr := startJetStream(t)
	const workers = 8
	conns := make([]*mqnats.Connector, workers)
	for i := range conns {
		conns[i], _ = newTestConnector(t, addr, nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for round := 0; round < 5; round++ {
		cfg := mq.StreamConfig{
			Name:     fmt.Sprintf("MQ_RACE_%d", round),
			Subjects: []string{fmt.Sprintf("mq.race.%d.>", round)},
			Storage:  mq.StorageMemory,
		}
		start := make(chan struct{})
		errCh := make(chan error, workers)
		var wg sync.WaitGroup
		for _, c := range conns {
			wg.Add(1)
			go func(c *mqnats.Connector) {
				defer wg.Done()
				<-start
				errCh <- c.EnsureStream(ctx, cfg)
			}(c)
		}
		close(start)
		wg.Wait()
		close(errCh)
		for err := range errCh {
			if err != nil {
				t.Fatalf("round %d concurrent ensure stream: %v", round, err)
			}
		}
	}
}
