package driver

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/sstallion/go-hid"
)

func TestInterruptedReadResumesWithoutResending(t *testing.T) {
	d := &DrunkDeerController{
		readFailed: make(chan struct{}),
		packetChan: make(chan DDPacket, 1),
	}
	reads := 0
	d.wg.Add(1)
	d.readReports(func(buf []byte, _ time.Duration) (int, error) {
		reads++
		switch reads {
		case 1:
			return 0, hid.ErrTimeout
		case 2:
			return -1, syscall.EINTR
		case 3:
			return -1, errors.New("Interrupted system call")
		case 4:
			return copy(buf, []byte{KEYBOARD_REPORT_ID, PACKET_IDENTITY, 2, 4}), nil
		default:
			return -1, errors.New("end of test")
		}
	})
	if p := <-d.packetChan; reads != 5 || p.Packet != PACKET_IDENTITY || string(p.Data) != "\x02\x04" {
		t.Fatalf("expected remap acknowledgment after interruption, got %v after %d reads", p, reads)
	}
}

func TestFatalReadInterruptsRemap(t *testing.T) {
	d := &DrunkDeerController{
		readFailed: make(chan struct{}),
		packetChan: make(chan DDPacket),
	}
	disconnected := errors.New("device disconnected")
	writes := 0
	err := d.sendRemapLayer(nil, 1, func([]byte) error {
		writes++
		d.wg.Add(1)
		go d.readReports(func([]byte, time.Duration) (int, error) {
			return -1, disconnected
		})
		return nil
	}, time.Second)
	d.wg.Wait()
	if writes != 1 || !errors.Is(err, disconnected) || !errors.Is(d.Flush(), disconnected) {
		t.Fatalf("writes=%d, remap=%v, flush=%v", writes, err, d.Flush())
	}
}
