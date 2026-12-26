package driver

import "math"

// Precision describes the B6 protocol. The zero value is legacy tenths
// (also used for offline editing). Hundredths encoding and fine UI steps
// are separate capabilities in the beta driver.
type Precision struct {
	hundredths bool
	fine       bool
}

func keyboardPrecision(kind, firmware int, fine bool) Precision {
	var threshold int
	switch kind {
	case 60:
		threshold = 21
	case 65:
		threshold = 19
	case 75:
		threshold = 35
	case 750: // A75 Pro shares the A75 layout, not its firmware threshold.
		threshold = 17
	case 754:
		threshold = 13
	default:
		return Precision{}
	}
	if firmware < threshold {
		return Precision{}
	}
	return Precision{hundredths: true, fine: fine}
}

func (p Precision) Scale() int {
	if p.hundredths {
		return 100
	}
	return 10
}

func (p Precision) Step() float64 {
	if p.fine {
		return 0.01
	}
	return 0.1
}

const MinActuation = 0.2

func (p Precision) MaxActuation() float64 {
	if p.hundredths {
		return 2
	}
	return 3.3
}

func (p Precision) MaxRT() float64 {
	if p.hundredths {
		return 2
	}
	return 3.1
}

func (p Precision) EncodeActuation(mm float32) byte {
	return byte(math.Round(max(MinActuation, min(float64(mm), p.MaxActuation())) * float64(p.Scale())))
}

func (p Precision) EncodeRT(mm float32) byte {
	return byte(math.Round(max(0, min(float64(mm), p.MaxRT())) * float64(p.Scale())))
}

// Use integer wire units so a boundary like 3.1 - 2.9 stays exactly two tenths.
func (p Precision) DownLimit(actuation byte) byte {
	return byte(max(0, int(p.EncodeRT(float32(p.MaxRT())))-int(actuation)))
}
