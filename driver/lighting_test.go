package driver

import "testing"

func TestTurboLightingPackets(t *testing.T) {
	for model, count := range map[string]int{KEYBOARD_G60: 6, KEYBOARD_G65: 6, KEYBOARD_G75: 7, KEYBOARD_A75: 7} {
		t.Run(model, func(t *testing.T) {
			d := &DrunkDeerController{packetQueue: make(chan []byte, 16)}
			d.identity.Store(&DDKeyboardIdentity{KeyboardModel: model})
			d.SendLEDModeSelect(0, SEQUENCE_CUSTOM, 9, 9, 0xff)
			d.SendCustomColorData(nil, 9, [3]byte{0, 0, 255}, true)
			close(d.packetQueue)
			if mode := <-d.packetQueue; mode[2] != 0 || mode[7] != 0xff {
				t.Fatalf("unexpected mode selection: %x", mode)
			}
			if len(d.packetQueue) != count {
				t.Fatalf("got %d color packets, want %d", len(d.packetQueue), count)
			}
			var keys []int
			for _, row := range GetLEDGrid(model) {
				keys = append(keys, row...)
			}
			for packet := range d.packetQueue {
				if packet[2] != 1 {
					t.Fatal("missing Turbo flag on color data")
				}
				for i := 8; packet[i] != 0xff; i += 4 {
					if len(keys) == 0 || packet[i] != 0x80|byte(keys[0]) || packet[i+1] != 0 || packet[i+2] != 0 || packet[i+3] != 255 {
						t.Fatalf("unexpected blue color data at offset %d: %x", i, packet)
					}
					keys = keys[1:]
				}
			}
			if len(keys) != 0 {
				t.Fatalf("missing LEDs: %v", keys)
			}
		})
	}
}
