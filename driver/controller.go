package driver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fatih/color"
	"github.com/sstallion/go-hid"
)

func (d *DrunkDeerController) GetIdentity() *DDKeyboardIdentity {
	return d.GetIdentityContext(context.Background())
}

func (d *DrunkDeerController) GetIdentityContext(ctx context.Context) *DDKeyboardIdentity {
	if d.identity.Load() == nil {
		d.SendIdentity()
		select {
		case <-d.identSig:
		case <-ctx.Done():
			return nil
		case <-d.readFailed:
			return nil
		case <-time.After(5 * time.Second):
		}
	}

	return d.identity.Load()
}

// RefreshIdentity requires exclusive use of the controller. A B5 reply
// updates the cache too, so require a new A0 02 00 response.
func (d *DrunkDeerController) RefreshIdentity() (*DDKeyboardIdentity, error) {
	if err := d.Flush(); err != nil {
		return nil, err
	}
	select {
	case <-d.identSig:
	default:
	}
	d.SendIdentity()
	if err := d.Flush(); err != nil {
		return nil, err
	}
	select {
	case <-d.identSig:
		return d.identity.Load(), nil
	case <-d.readFailed:
		return nil, d.readErr
	case <-d.stop:
		return nil, fmt.Errorf("controller closed during identity readback")
	case <-time.After(2 * time.Second):
		return nil, fmt.Errorf("identity readback timed out")
	}
}

func (d *DrunkDeerController) ReadError() error {
	select {
	case <-d.readFailed:
		return d.readErr
	default:
		return nil
	}
}

func (d *DrunkDeerController) GetActuations() []byte {
	// No way to get actuations from device because it only echoes whatever you throw at it (if it's valid)

	return d.actuations
}

func (d *DrunkDeerController) sendReport(p []byte) error {
	if err := d.ReadError(); err != nil {
		return err
	}
	d.Log("Sending report: %x", p)
	report := reportPool.Get().([]byte)
	report[0] = KEYBOARD_REPORT_ID

	if len(p) > 63 {
		p = p[:63]
	}

	copy(report[1:], p)

	n, err := d.device.Write(report)
	if err == nil && n != len(report) {
		err = io.ErrShortWrite
	}
	reportPool.Put(report)
	if err != nil {
		d.Log("Write error: %v", err)
	}
	return err
}

func (d *DrunkDeerController) SetDebug(debug bool) {
	d.debug.Store(debug)
}

func (d *DrunkDeerController) Log(str string, v ...interface{}) {
	if !d.debug.Load() {
		return
	}

	ts := time.Now().Format("15:04:05.000")
	if str[len(str)-1] != '\n' {
		str += "\n"
	}
	fmt.Fprintf(color.Output, color.HiGreenString("[DEBUG %s] ", ts)+str, v...)
}

func (d *DrunkDeerController) sendRows(data []byte, sender func(uint8, []byte)) {
	for i := 0; i < len(data); i += KEYS_PER_ROW {
		end := i + KEYS_PER_ROW
		if end > len(data) {
			end = len(data)
		}
		sender(uint8(i/KEYS_PER_ROW), data[i:end])
	}
}

func (d *DrunkDeerController) LoadActuations(actuations []byte) {
	if len(actuations) != LAYOUT_SIZE {
		panic("Actuations length does not match keyboard layout length")
	}
	d.actuations = actuations
	d.sendRows(d.actuations, d.SendModifyRow)
}

func (d *DrunkDeerController) LoadDownstrokes(downstrokes []byte) {
	if len(downstrokes) != LAYOUT_SIZE {
		panic("Downstrokes length does not match keyboard layout length")
	}
	d.downstrokes = downstrokes
	d.sendRows(d.downstrokes, d.SendDownstrokes)
}

func (d *DrunkDeerController) LoadUpstrokes(upstrokes []byte) {
	if len(upstrokes) != LAYOUT_SIZE {
		panic("Upstrokes length does not match keyboard layout length")
	}
	d.upstrokes = upstrokes
	d.sendRows(d.upstrokes, d.SendUpstrokes)
}

// #region Modifiers
func (d *DrunkDeerController) ModifyActuationsByNames(names []string, actuations byte) {
	model := KEYBOARD_A75
	if identity := d.identity.Load(); identity != nil {
		model = identity.KeyboardModel
	}
	for _, name := range names {
		index := GetIndexByKey(name, model)
		if index != -1 {
			d.actuations[index] = actuations
		}
	}
}

func (d *DrunkDeerController) ModifyActuationsByIndexes(indexes []int, actuation byte) {
	for _, index := range indexes {
		if index >= 0 && index < len(d.actuations) {
			d.actuations[index] = actuation
		}
	}
}

func (d *DrunkDeerController) ModifyAllActuations(actuation byte) {
	for i := range d.actuations {
		d.actuations[i] = actuation
	}
}

// #endregion

func (d *DrunkDeerController) WriteDefaults() {
	d.ModifyAllActuations(d.GetIdentity().Precision.EncodeActuation(2))
	clear(d.downstrokes)
	clear(d.upstrokes)

	d.Log("Writing defaults")
	d.SendLEDModeDisable()
	d.SendRapidTriggerTurbo(false, false)

	for i := 0; i < len(d.actuations); i += KEYS_PER_ROW {
		end := i + KEYS_PER_ROW
		if end > len(d.actuations) {
			end = len(d.actuations)
		}
		rowIndex := uint8(i / KEYS_PER_ROW)

		row := d.actuations[i:end]
		d.SendModifyRow(rowIndex, row)

		downstrokes := d.downstrokes[i:end]
		d.SendDownstrokes(rowIndex, downstrokes)

		upstrokes := d.upstrokes[i:end]
		d.SendUpstrokes(rowIndex, upstrokes)
	}

	d.Log("Defaults written")
}

func (d *DrunkDeerController) Close() error {
	var closeErr error
	d.closeOnce.Do(func() {
		close(d.stop)
		close(d.packetQueue)

		done := make(chan struct{})
		go func() {
			d.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			closeErr = fmt.Errorf("timeout waiting for goroutines to exit")
		}
	})
	return closeErr
}

func NewDrunkDeerController(device *hid.Device) *DrunkDeerController {
	controller := &DrunkDeerController{
		device:         device,
		identSig:       make(chan struct{}, 1),
		remapAck:       make(chan struct{}, 1),
		turboAck:       make(chan []byte, 1),
		performanceAck: make(chan []byte, 1),
		tracking:       make(chan []byte, 3),
		readFailed:     make(chan struct{}),
		packetChan:     make(chan DDPacket),
		packetQueue:    make(chan []byte, 10),
		stop:           make(chan struct{}),
		Light:          &DDLight{},
	}

	controller.actuations = make([]byte, LAYOUT_SIZE)
	controller.downstrokes = make([]byte, LAYOUT_SIZE)
	controller.upstrokes = make([]byte, LAYOUT_SIZE)

	for i := 0; i < LAYOUT_SIZE; i++ {
		controller.actuations[i] = DEFAULT_ACTUATION
		controller.downstrokes[i] = 0x00
		controller.upstrokes[i] = 0x00
	}

	controller.wg.Add(3)
	go controller.drunkDeerMessageReceiver()

	go controller.readReports(device.ReadWithTimeout)
	go controller.drunkDeerReporter(controller.sendReport)

	return controller
}

func (d *DrunkDeerController) readReports(read func([]byte, time.Duration) (int, error)) {
	defer d.wg.Done()
	defer close(d.packetChan)
	for {
		select {
		case <-d.stop:
			return
		default:
		}

		buf := make([]byte, 64)
		n, err := read(buf, 50*time.Millisecond)
		if errors.Is(err, hid.ErrTimeout) {
			continue
		}
		if err != nil {
			// go-hid can return strerror(errno) as a plain string instead of an errno.
			if errors.Is(err, syscall.EINTR) || strings.EqualFold(err.Error(), "interrupted system call") {
				d.Log("HID read interrupted: %v; retrying read", err)
				continue
			}
			d.readErr = fmt.Errorf("HID read failed: %w", err)
			close(d.readFailed)
			d.Log("%v", d.readErr)
			return
		}
		if n < 2 {
			d.Log("Ignoring short HID report (%d bytes)", n)
			continue
		}
		if buf[0] != KEYBOARD_REPORT_ID {
			d.Log("Alternate report ID 0x%02x: %x", buf[0], buf[1:n])
			continue
		}
		select {
		case d.packetChan <- DDPacket{Packet: buf[1], Data: buf[2:n]}:
		case <-d.stop:
			return
		}
	}
}

func (d *DrunkDeerController) drunkDeerReporter(send func([]byte) error) {
	defer d.wg.Done()
	for p := range d.packetQueue {
		if d.writeErr == nil {
			switch {
			case p[0] == PACKET_TURBORT:
				d.writeErr = d.sendTurboReport(p, send, 2*time.Second)
			case p[0] == PACKET_MODIFYKEY && isPerformanceOp(p[1]):
				d.writeErr = d.sendPerformanceReport(p, send, 2*time.Second)
			default:
				d.writeErr = send(p)
			}
		}
		packetPool.Put(p)
		if d.ReadError() == nil {
			time.Sleep(5 * time.Millisecond)
		}
		d.packetWg.Done()
	}
}

func (d *DrunkDeerController) drunkDeerMessageReceiver() {
	i := 0
	defer d.wg.Done()
	for p := range d.packetChan {
		i += 1

		// Physical travel samples are for the live tester only, even in debug mode.
		if p.Packet == PACKET_KEYTRACKING {
			select {
			case d.tracking <- p.Data:
			default:
			}
			continue
		}
		d.Log("%d Packet received: %02x%x", i, p.Packet, p.Data)
		switch p.Packet {
		case PACKET_IDENTITY:
			// A0 02 04 acknowledges a remap, while A0 02 00 identifies the device.
			if len(p.Data) >= 2 && p.Data[0] == 2 && p.Data[1] == 4 {
				select {
				case d.remapAck <- struct{}{}:
				default:
				}
				continue
			}
			if len(p.Data) < 16 || p.Data[0] != 2 || p.Data[1] != 0 {
				continue
			}
			if len(bytes.Trim(p.Data[2:], "\x00")) == 0 {
				d.Log("Ignoring zero-filled A0 02 00 response")
				continue
			}

			versionBytes := p.Data[6:8]
			model, keyboardType := DetectKeyboardModel(p.Data[3:6])
			// The web driver concatenates the decimal version components.
			version, _ := strconv.Atoi(fmt.Sprintf("%d%d", versionBytes[1], versionBytes[0]))
			precision := keyboardPrecision(keyboardType, version, len(p.Data) > 24 && p.Data[24] != 0)
			ident := DDKeyboardIdentity{
				KeyboardModel:   model,
				KeyboardType:    keyboardType,
				Precision:       precision,
				FirmwareVersion: fmt.Sprintf("0.%03d", version),
				RapidTrigger:    p.Data[15] != 0,
				Turbo:           p.Data[14] != 0,
			}
			// Identity data excludes the command byte. WebHID offsets 18,
			// 19 and 30 carry RDT, LW and RT Match respectively.
			if len(p.Data) >= 19 {
				ident.RDT = p.Data[17] == 1
				ident.LW = p.Data[18] == 1
			}
			if len(p.Data) >= 30 {
				ident.RTMatch = p.Data[29] == 1
			}
			d.Log("Identity: model=%s firmware=%s Turbo=%t Rapid Trigger=%t",
				model, ident.FirmwareVersion, ident.Turbo, ident.RapidTrigger)
			d.Log("B6 precision: x%d step=%g mm actuation=%g..%g mm RT Up=0..%g mm RT Down=0..max(0,%g-actuation) mm",
				precision.Scale(), precision.Step(), MinActuation, precision.MaxActuation(), precision.MaxRT(), precision.MaxRT())
			d.identity.Store(&ident)
			select {
			case d.identSig <- struct{}{}:
			default:
			}
		case PACKET_LEDMODESEL:
			if len(p.Data) < 6 {
				continue
			}
			d.Light.Direction = p.Data[2]
			d.Light.Sequence = p.Data[3]
			d.Light.Speed = p.Data[4]
			d.Light.Brightness = p.Data[5]
		case PACKET_TURBORT:
			if len(p.Data) < 8 {
				continue
			}
			d.Log("Turbo packet received: %x", p.Data)
			select {
			case d.turboAck <- p.Data:
			default:
			}
		case PACKET_MODIFYKEY:
			if len(p.Data) >= 3 && isPerformanceOp(p.Data[0]) {
				select {
				case d.performanceAck <- p.Data:
				default:
				}
			}
		default:
			d.Log("Unknown packet type: %x", p.Packet)
			d.Log("Data: %x", p.Data)
		}
	}
}
