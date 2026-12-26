package driver

import (
	"testing"
	"time"
)

func TestFirmwarePrecision(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   [3]byte
		fw   byte
	}{
		{"G60", [3]byte{11, 3, 1}, 21},
		{"G65", [3]byte{11, 2, 1}, 19},
		{"G65 alternate", [3]byte{15, 1, 1}, 19},
		{"A75", [3]byte{11, 1, 1}, 35},
		{"A75 alternate", [3]byte{11, 4, 1}, 35},
		{"A75 Pro", [3]byte{11, 4, 3}, 17},
		{"G75", [3]byte{11, 4, 5}, 13},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &DrunkDeerController{packetChan: make(chan DDPacket), identSig: make(chan struct{}, 1)}
			d.wg.Add(1)
			go d.drunkDeerMessageReceiver()
			defer func() {
				close(d.packetChan)
				d.wg.Wait()
			}()
			for _, test := range []struct {
				fw, fine byte
				scale    int
				step     float64
			}{{tc.fw - 1, 1, 10, .1}, {tc.fw, 0, 100, .1}, {tc.fw, 1, 100, .01}} {
				data := make([]byte, 62)
				data[0], data[2], data[6], data[24] = 2, 1, test.fw, test.fine
				copy(data[3:], tc.id[:])
				d.packetChan <- DDPacket{Packet: PACKET_IDENTITY, Data: data}
				select {
				case <-d.identSig:
				case <-time.After(time.Second):
					t.Fatal("identity timeout")
				}
				p := d.GetIdentity().Precision
				if p.Scale() != test.scale || p.Step() != test.step {
					t.Fatalf("firmware %d flag %d: scale=%d step=%g", test.fw, test.fine, p.Scale(), p.Step())
				}
			}
		})
	}
}

func TestLowRTReports(t *testing.T) {
	for _, tc := range []struct {
		fw   int
		want []byte
	}{{20, []byte{0, 1, 2, 3}}, {21, []byte{0, 10, 20, 30}}} {
		p := keyboardPrecision(60, tc.fw, true)
		for i, mm := range []float32{0, .1, .2, .3} {
			keys := []byte{p.EncodeRT(mm)}
			down := BuildModifyRowDownstroke(0, keys)
			up := BuildModifyRowUpstroke(0, keys)
			if down[1] != 4 || up[1] != 5 || down[4] != tc.want[i] || up[4] != tc.want[i] {
				t.Fatalf("firmware %d at %g mm: down=%d up=%d", tc.fw, mm, down[4], up[4])
			}
		}
	}
	p := keyboardPrecision(60, 21, true)
	if p.EncodeRT(.29) != 29 || p.EncodeActuation(.29) != 29 || p.EncodeActuation(0) != 20 ||
		p.EncodeRT(3.1) != 200 || p.EncodeActuation(3.3) != 200 || p.DownLimit(183) != 17 {
		t.Fatal("incorrect high precision rounding or limits")
	}
}
