package driver

import (
	"strings"
	"testing"
	"time"
)

func TestPerformanceQueue(t *testing.T) {
	for _, failure := range []string{"", "wrong operation", "wrong chunk"} {
		t.Run("transfer "+failure, func(t *testing.T) {
			d := &DrunkDeerController{
				packetQueue:    make(chan []byte, 10),
				packetChan:     make(chan DDPacket, 2),
				performanceAck: make(chan []byte, 1),
				stop:           make(chan struct{}),
			}
			sent := make(chan [4]byte, 10)
			d.wg.Add(2)
			go d.drunkDeerMessageReceiver()
			go d.drunkDeerReporter(func(p []byte) error {
				sent <- [4]byte(p)
				return nil
			})
			defer func() {
				close(d.packetChan)
				d.Close()
			}()
			keys := make([]byte, LAYOUT_SIZE)
			d.LoadActuations(keys)
			d.LoadDownstrokes(keys)
			d.LoadUpstrokes(keys)
			for _, op := range []byte{1, 4, 5} {
				for chunk := byte(0); chunk < 3; chunk++ {
					want := [4]byte{PACKET_MODIFYKEY, op, 0, chunk}
					select {
					case got := <-sent:
						if got != want {
							t.Fatalf("sent %x, want %x", got, want)
						}
					case <-time.After(time.Second):
						t.Fatalf("missing write %x", want)
					}
					reply := []byte{op, 0, chunk}
					if op == 1 && chunk == 2 {
						// Simulate a slow final actuation chunk and unrelated tracking reply.
						d.packetChan <- DDPacket{Packet: PACKET_MODIFYKEY, Data: []byte{3, 0, 0}}
						select {
						case next := <-sent:
							t.Fatalf("sent %x before final actuation acknowledgment", next)
						case <-time.After(20 * time.Millisecond):
						}
						switch failure {
						case "wrong operation":
							reply[0] = 4
						case "wrong chunk":
							reply[2] = 1
						}
					}
					d.packetChan <- DDPacket{Packet: PACKET_MODIFYKEY, Data: reply}
					if op == 1 && chunk == 2 && failure != "" {
						if err := d.Flush(); err == nil || !strings.Contains(err.Error(), "mismatch") || len(sent) != 0 {
							t.Fatalf("expected abort on mismatch, err=%v extra writes=%d", err, len(sent))
						}
						return
					}
				}
			}
			if err := d.Flush(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPerformanceTimeoutDiscardsStaleAck(t *testing.T) {
	d := &DrunkDeerController{performanceAck: make(chan []byte, 1)}
	report := BuildModifyRowUpstroke(2, nil)
	d.performanceAck <- report[1:]
	writes := 0
	err := d.sendPerformanceReport(report, func([]byte) error {
		writes++
		return nil
	}, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out") || writes != 1 {
		t.Fatalf("expected timeout without retry, writes=%d err=%v", writes, err)
	}
}
