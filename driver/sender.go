package driver

import (
	"fmt"
	"time"
)

func (d *DrunkDeerController) SendIdentity() {
	report := BuildIdentity()
	d.QueuePacket(report)
}

func (d *DrunkDeerController) SendLEDModeSelect(direction, sequence, speed, brightness, rgb byte) {
	report := BuildLEDModeSelect(direction, sequence, speed, brightness, rgb)
	d.QueuePacket(report)
}

func (d *DrunkDeerController) SendCustomColorPacket(colorData []byte, brightness byte, turbo bool) {
	report := BuildCustomColorPacket(colorData, brightness, turbo)
	d.QueuePacket(report)
}

func (d *DrunkDeerController) SendCustomColorData(colors map[int][3]byte, brightness byte, defaultColor [3]byte, turbo bool) {
	const chunkSize = COLORS_PER_PACKET * BYTES_PER_KEY

	model := KEYBOARD_G60
	if identity := d.identity.Load(); identity != nil {
		model = identity.KeyboardModel
	}

	var flat []byte
	for _, row := range GetLEDGrid(model) {
		for _, idx := range row {
			rgb, ok := colors[idx]
			if !ok {
				rgb = defaultColor
			}
			d.Log("color[%d] = %02x %02x %02x", idx, rgb[0], rgb[1], rgb[2])
			flat = append(flat, CUSTOM_COLOR_PADDING|byte(idx), rgb[0], rgb[1], rgb[2])
		}
	}

	// The web driver sends a fixed number of chunks. Only pad with an
	// empty packet when the grid ends before the last chunk (e.g. G60).
	packets := 7
	if model == KEYBOARD_G60 || model == KEYBOARD_G65 {
		packets = 6
	}
	for range packets {
		n := min(chunkSize, len(flat))
		d.SendCustomColorPacket(flat[:n], brightness, turbo)
		flat = flat[n:]
	}
}

func (d *DrunkDeerController) SendLEDModeDisable() {
	report := BuildLEDModeDisable()
	d.QueuePacket(report)
}

func (d *DrunkDeerController) SendModifyRow(row uint8, keys []byte) {
	report := BuildModifyRowActuation(row, keys)
	d.QueuePacket(report)
}

func (d *DrunkDeerController) SendRapidTriggerTurbo(rt, turbo bool) {
	report := BuildRapidTriggerTurbo(rt, turbo)
	if id := d.identity.Load(); id != nil {
		report = append(report, 0, BoolToByte(id.LW)|BoolToByte(id.RDT)<<1, BoolToByte(id.RTMatch))
	}
	d.QueuePacket(report)
}

// Keep the reporter blocked until the keyboard confirms both switches.
// The response excludes the B5 command byte, unlike the outgoing report.
func (d *DrunkDeerController) sendTurboReport(report []byte, send func([]byte) error, timeout time.Duration) error {
	select {
	case <-d.turboAck: // discard a reply received before this command
	default:
	}
	if err := send(report); err != nil {
		return fmt.Errorf("Turbo/RT (B5) write: %w", err)
	}
	select {
	case reply := <-d.turboAck:
		if reply[6] != report[7] || reply[7] != report[8] {
			return fmt.Errorf("Turbo/RT (B5) mismatch: requested %d/%d, keyboard reported %d/%d",
				report[7], report[8], reply[6], reply[7])
		}
		if current := d.identity.Load(); current != nil {
			updated := *current
			updated.Turbo = reply[6] != 0
			updated.RapidTrigger = reply[7] != 0
			d.identity.CompareAndSwap(current, &updated)
		}
		d.Log("B5 confirmed: Turbo=%t Rapid Trigger=%t", reply[6] != 0, reply[7] != 0)
		return nil
	case <-d.readFailed:
		return fmt.Errorf("Turbo/RT (B5): %w", d.readErr)
	case <-d.stop:
		return fmt.Errorf("controller closed while waiting for Turbo/RT (B5)")
	case <-time.After(timeout):
		return fmt.Errorf("Turbo/RT (B5) acknowledgment timed out")
	}
}

// Travel tracking also uses B6 (03), but returns B7 samples instead.
func isPerformanceOp(op byte) bool {
	return op == 0x01 || op == 0x04 || op == 0x05
}

func (d *DrunkDeerController) sendPerformanceReport(report []byte, send func([]byte) error, timeout time.Duration) error {
	op, chunk := report[1], report[3]
	select {
	case <-d.performanceAck: // discard a reply predating this write
	default:
	}
	start := time.Now()
	if err := send(report); err != nil {
		return fmt.Errorf("B6 op=%02x chunk=%d write: %w", op, chunk, err)
	}
	select {
	case reply := <-d.performanceAck:
		// The receiver strips the B6 command byte.
		if reply[0] != op || reply[1] != report[2] || reply[2] != chunk {
			return fmt.Errorf("B6 acknowledgment mismatch: expected %x, received %x", report[1:4], reply[:3])
		}
		d.Log("B6 acknowledged: op=%02x chunk=%d latency=%v", op, chunk, time.Since(start))
		return nil
	case <-d.readFailed:
		return fmt.Errorf("B6 op=%02x chunk=%d: %w", op, chunk, d.readErr)
	case <-d.stop:
		return fmt.Errorf("controller closed while waiting for B6 op=%02x chunk=%d", op, chunk)
	case <-time.After(timeout):
		return fmt.Errorf("B6 op=%02x chunk=%d acknowledgment timed out", op, chunk)
	}
}

func (d *DrunkDeerController) SendDownstrokes(row uint8, keys []byte) {
	report := BuildModifyRowDownstroke(row, keys)
	d.QueuePacket(report)
}

func (d *DrunkDeerController) SendUpstrokes(row uint8, keys []byte) {
	report := BuildModifyRowUpstroke(row, keys)
	d.QueuePacket(report)
}

func (d *DrunkDeerController) SendClearRTPData() {
	d.QueuePacket([]byte{0xAA, 0x00, 0x01})
}

func (d *DrunkDeerController) SendRemapData(keys map[int]*RemapKey, layer byte) error {
	// Keep the queue idle while a remap is in flight. The beta driver uses
	// the command header for acknowledgment, so only one chunk can be pending.
	d.mu.Lock()
	defer d.mu.Unlock()
	d.packetWg.Wait()
	if err := d.ReadError(); err != nil {
		return err
	}
	if d.writeErr != nil {
		return fmt.Errorf("cannot start remap after a failed write: %w", d.writeErr)
	}
	err := d.sendRemapLayer(keys, layer, d.sendReport, 2*time.Second)
	if err != nil {
		// A late reply must not be used by another transfer on this connection.
		d.writeErr = err
	}
	return err
}

func (d *DrunkDeerController) sendRemapLayer(keys map[int]*RemapKey, layer byte, send func([]byte) error, timeout time.Duration) error {
	for chunk := byte(1); chunk <= 14; chunk++ {
		report := BuildRemapChunk(layer, chunk, keys)
		select {
		case <-d.remapAck: // discard an unsolicited reply
		default:
		}
		if err := send(report); err != nil {
			return fmt.Errorf("layer %d chunk %d/14: %w", layer, chunk, err)
		}
		select {
		case <-d.remapAck:
		case <-d.readFailed:
			return fmt.Errorf("layer %d chunk %d/14: %w", layer, chunk, d.readErr)
		case <-time.After(timeout):
			return fmt.Errorf("layer %d chunk %d/14: keyboard acknowledgment timed out", layer, chunk)
		}
	}
	return nil
}

func (d *DrunkDeerController) QueuePacket(p []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()

	packet := packetPool.Get().([]byte)
	n := len(p)
	if n > 63 {
		n = 63
	}
	copy(packet, p)
	for i := n; i < 63; i++ {
		packet[i] = 0
	}

	d.packetWg.Add(1)
	d.packetQueue <- packet
}

func (d *DrunkDeerController) Flush() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.packetWg.Wait()
	if err := d.ReadError(); err != nil {
		return err
	}
	return d.writeErr
}
