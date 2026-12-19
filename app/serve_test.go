package app

import (
	"testing"

	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/share"
)

// The raw tap hands every block to the hub (for the servers) and then to the next consumer.
func TestRawTapPublishesAndChains(t *testing.T) {
	r := &Receiver{hub: share.NewHub()}
	sub := r.hub.Subscribe("d1", 4)
	defer sub.Close()
	var chained int
	tap := r.rawTap("d1", func(*driver.Block) { chained++ })
	tap(&driver.Block{Format: driver.FormatCU8, Rate: 1000, Samples: make([]byte, 8)})
	select {
	case b := <-sub.Blocks():
		b.Release()
	default:
		t.Fatal("the block did not reach the hub")
	}
	if chained != 1 {
		t.Fatalf("next consumer saw %d blocks", chained)
	}
}
