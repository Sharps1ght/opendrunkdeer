package driver

import (
	"context"
	"errors"
	"time"
)

// TravelFrame contains one complete scan, in the keyboard's firmware units.
type TravelFrame [LAYOUT_SIZE]byte

func (frame *TravelFrame) readChunk(data []byte, expected int) error {
	// Data excludes report ID and B7. Three chunks carry 59 + 59 + 8 keys.
	if len(data) < 3 || int(data[2]) != expected || expected > 2 {
		return errors.New("unexpected key travel chunk")
	}
	start := expected * KEYS_PER_ROW
	n := min(KEYS_PER_ROW, len(frame)-start)
	if len(data) < 3+n {
		return errors.New("incomplete key travel chunk")
	}
	for i, v := range data[3 : 3+n] {
		if v < 2 { // Same idle noise floor as the beta driver.
			v = 0
		}
		frame[start+i] = v
	}
	return nil
}

// TrackTravel uses an exclusively opened controller. Request the next scan
// only after receiving the previous one, as in the beta driver.
func (d *DrunkDeerController) TrackTravel(ctx context.Context, update func(TravelFrame)) error {
	send := func(on bool) error {
		d.QueuePacket(BuildKeyTracking(on))
		return d.Flush()
	}
	return d.trackTravel(ctx, send, update)
}

func (d *DrunkDeerController) trackTravel(ctx context.Context, send func(bool) error, update func(TravelFrame)) (err error) {
	if ctx.Err() != nil {
		return nil
	}
	defer func() { err = errors.Join(err, send(false)) }()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for ctx.Err() == nil {
		if err := send(true); err != nil {
			return err
		}
		timer.Reset(time.Second)
		var frame TravelFrame
		for i := 0; i < 3; i++ {
			select {
			case <-ctx.Done():
				return nil
			case <-d.readFailed:
				return d.ReadError()
			case <-timer.C:
				return errors.New("keyboard did not return a complete travel scan")
			case data := <-d.tracking:
				if err := frame.readChunk(data, i); err != nil {
					return err
				}
			}
		}
		update(frame)
		timer.Reset(20 * time.Millisecond)
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
	}
	return nil
}
