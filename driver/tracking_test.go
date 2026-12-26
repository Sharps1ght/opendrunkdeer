package driver

import (
	"context"
	"slices"
	"testing"
)

func TestTravelScan(t *testing.T) {
	d := &DrunkDeerController{tracking: make(chan []byte, 3)}
	for i, n := range []int{59, 59, 8} {
		data := make([]byte, n+3)
		data[2], data[3], data[4], data[n+2] = byte(i), byte(10+i), 1, byte(100+i)
		d.tracking <- data
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var commands []bool
	var got TravelFrame
	err := d.trackTravel(ctx, func(start bool) error {
		commands = append(commands, start)
		return nil
	}, func(frame TravelFrame) {
		got = frame
		cancel()
	})
	want := TravelFrame{0: 10, 58: 100, 59: 11, 117: 101, 118: 12, 125: 102}
	if err != nil || got != want || !slices.Equal(commands, []bool{true, false}) {
		t.Fatalf("scan: %v, commands: %v, error: %v", got, commands, err)
	}
}

func TestInvalidTravelScanStops(t *testing.T) {
	for _, data := range [][]byte{nil, {0, 0, 0, 10}, {0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0}} {
		d := &DrunkDeerController{tracking: make(chan []byte, 1)}
		d.tracking <- data
		var commands []bool
		err := d.trackTravel(context.Background(), func(start bool) error {
			commands = append(commands, start)
			return nil
		}, func(TravelFrame) { t.Error("published partial scan") })
		if err == nil || !slices.Equal(commands, []bool{true, false}) {
			t.Fatalf("invalid scan: %v, commands: %v", err, commands)
		}
	}
}
