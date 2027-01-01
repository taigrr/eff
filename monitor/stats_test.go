package monitor

import (
	"testing"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

func TestStatsSnapshotsAreIndependent(t *testing.T) {
	monitor := New(Config{})
	if got := monitor.Stats(); got != (Stats{}) {
		t.Fatalf("initial Stats() = %+v, want zero statistics", got)
	}

	input := &probing.Statistics{
		PacketsSent: 12,
		PacketsRecv: 9,
		PacketLoss:  25,
		MinRtt:      2 * time.Millisecond,
		AvgRtt:      5 * time.Millisecond,
		MaxRtt:      11 * time.Millisecond,
	}
	want := Stats{
		PacketsSent: 12,
		PacketsRecv: 9,
		PacketLoss:  25,
		MinRTT:      2 * time.Millisecond,
		AvgRTT:      5 * time.Millisecond,
		MaxRTT:      11 * time.Millisecond,
	}
	monitor.handleFinish(input)
	snapshot := monitor.Stats()
	if snapshot != want {
		t.Fatalf("Stats() = %+v, want %+v", snapshot, want)
	}

	// Neither the pinger's input nor the caller's copy owns the stored stats.
	*input = probing.Statistics{}
	callerCopy := snapshot
	callerCopy.PacketsSent = 999
	callerCopy.MinRTT = time.Hour
	if got := monitor.Stats(); got != want {
		t.Fatalf("Stats() after external mutation = %+v, want %+v (caller copy: %+v)", got, want, callerCopy)
	}

	// A new report replaces every field, including zero values, without
	// retroactively changing an earlier snapshot.
	monitor.handleFinish(&probing.Statistics{})
	if got := monitor.Stats(); got != (Stats{}) {
		t.Fatalf("Stats() after empty report = %+v, want zero statistics", got)
	}
	if snapshot != want {
		t.Fatalf("earlier snapshot = %+v, want %+v", snapshot, want)
	}
}

func TestStatsConcurrentReportsAreCoherent(t *testing.T) {
	monitor := New(Config{})
	input := &probing.Statistics{
		PacketsSent: 10,
		PacketsRecv: 7,
		PacketLoss:  30,
		MinRtt:      time.Millisecond,
		AvgRtt:      3 * time.Millisecond,
		MaxRtt:      8 * time.Millisecond,
	}
	want := Stats{
		PacketsSent: 10,
		PacketsRecv: 7,
		PacketLoss:  30,
		MinRTT:      time.Millisecond,
		AvgRTT:      3 * time.Millisecond,
		MaxRTT:      8 * time.Millisecond,
	}
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for range 1000 {
			monitor.handleFinish(input)
			monitor.handleFinish(&probing.Statistics{})
		}
	}()
	close(start)
	for range 1000 {
		if got := monitor.Stats(); got != want && got != (Stats{}) {
			t.Errorf("Stats() = %+v, want a complete report or zero statistics", got)
			break
		}
	}
	<-done
}
