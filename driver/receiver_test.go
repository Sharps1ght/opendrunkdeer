package driver

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/sstallion/go-hid"
)

func TestZeroFilledReplyPreservesA75Identity(t *testing.T) {
	d := &DrunkDeerController{
		packetChan: make(chan DDPacket, 2),
		identSig:   make(chan struct{}, 2),
		remapAck:   make(chan struct{}, 1),
	}
	d.packetChan <- DDPacket{Packet: PACKET_IDENTITY, Data: []byte{
		2, 0, 1, 0x0b, 4, 3, 0x17, 0, 0, 0x1e, 0x2b, 0x56, 0, 1, 1, 1,
	}}
	empty := make([]byte, 62)
	empty[0] = 2
	d.packetChan <- DDPacket{Packet: PACKET_IDENTITY, Data: empty}
	close(d.packetChan)
	d.wg.Add(1)
	d.drunkDeerMessageReceiver()
	id := d.identity.Load()
	if id == nil || id.KeyboardModel != KEYBOARD_A75 || !id.Turbo || !id.RapidTrigger {
		t.Fatalf("lost A75 identity: %+v", id)
	}
	if len(d.identSig) != 1 || len(d.remapAck) != 0 {
		t.Fatal("empty report signaled an identity or remap acknowledgment")
	}
}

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
