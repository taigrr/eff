package monitor

import (
	"fmt"
	"testing"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

// Exercise complete cycles rather than seeding private state: the second outage
// must start a new clock, and successful probes must reset the failure streak.
func TestRepeatedOutageRecovery(t *testing.T) {
	for _, threshold := range []int{1, 2, 3, 5} {
		t.Run(fmt.Sprintf("threshold_%d", threshold), func(t *testing.T) {
			const target = "192.0.2.1"
			var events []Event
			var pings []probing.Packet
			var monitor *Monitor
			monitor = New(Config{
				Target: target, Threshold: threshold,
				OnStateChange: func(event Event) {
					// Public snapshot access must remain safe inside callbacks.
					if got := monitor.State(); got != event.State {
						t.Errorf("callback state = %v, event = %v", got, event.State)
					}
					_ = monitor.Stats()
					events = append(events, event)
				},
				OnPing: func(seq int, rtt time.Duration) {
					if monitor.State() != StateUp {
						t.Error("OnPing observed a non-up state")
					}
					pings = append(pings, probing.Packet{Seq: seq, Rtt: rtt})
				},
			})
			receive := func() {
				t.Helper()
				packet := probing.Packet{Seq: len(pings) + 1, Rtt: time.Duration(len(pings)+1) * time.Millisecond}
				monitor.handleRecv(&packet)
				if len(pings) != packet.Seq || pings[len(pings)-1].Seq != packet.Seq || pings[len(pings)-1].Rtt != packet.Rtt {
					t.Fatalf("OnPing did not preserve packet: %+v", pings)
				}
			}
			var previousRecovery time.Time
			for cycle := range 2 {
				before := time.Now()
				initial := StateUp
				if cycle == 0 {
					initial = StateUnknown
				}
				for failure := 1; failure < threshold; failure++ {
					monitor.handleFailure()
					if monitor.State() != initial || len(events) != cycle*2 {
						t.Fatalf("cycle %d: premature outage at failure %d", cycle, failure)
					}
				}
				monitor.handleFailure()
				if len(events) != cycle*2+1 || monitor.State() != StateDown {
					t.Fatal("missing down transition")
				}
				down := events[len(events)-1]
				if down.State != StateDown || down.Target != target || down.Timestamp.Before(before) || down.Timestamp.After(time.Now()) {
					t.Fatalf("invalid down event: %+v", down)
				}
				if !down.DownSince.IsZero() || down.Duration != 0 {
					t.Fatalf("down event has recovery metadata: %+v", down)
				}
				// More failed probes must neither re-emit down nor move the outage clock.
				monitor.handleFailure()
				monitor.handleFailure()
				if len(events) != cycle*2+1 {
					t.Fatal("duplicate down event")
				}
				receive()
				after := time.Now()
				if len(events) != cycle*2+2 {
					t.Fatal("missing recovery event")
				}
				up := events[len(events)-1]
				if up.State != StateUp || up.Target != target || up.Timestamp.Before(down.Timestamp) || up.Timestamp.After(after) {
					t.Fatalf("invalid recovery event: %+v", up)
				}
				if up.DownSince.Before(before) || up.DownSince.After(down.Timestamp) || up.DownSince.Before(previousRecovery) {
					t.Fatalf("recovery has wrong outage start: %+v", up)
				}
				if up.Duration < up.Timestamp.Sub(up.DownSince) || up.Duration > after.Sub(up.DownSince) {
					t.Fatalf("recovery duration outside observed bounds: %+v", up)
				}
				previousRecovery = up.Timestamp
				receive()
				if len(events) != cycle*2+2 {
					t.Fatal("duplicate up event")
				}
			}
		})
	}
}
