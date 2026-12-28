package gui

import (
	"strconv"

	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
)

// This estimates transitions from sampled travel, never from OS events.
// Compare integer firmware units so an exact threshold is inclusive.
type travelModel struct {
	actuation, down, up []byte
	rapid               bool
	keys                [driver.LAYOUT_SIZE]travelKey
}

type travelKey struct {
	active, armed bool
	extreme       byte
}

func newTravelModel(profile *Profile, precision driver.Precision) *travelModel {
	act, down, up := profile.keySettings(precision)
	return &travelModel{actuation: act, down: down, up: up, rapid: profile.RapidTrigger.Enabled}
}

func (m *travelModel) update(i int, depth byte) bool {
	k := &m.keys[i]
	before := k.active
	switch {
	case depth == 0:
		*k = travelKey{}
	case !m.rapid:
		k.active = depth >= m.actuation[i]
	case !k.armed:
		if depth >= m.actuation[i] {
			k.active, k.armed, k.extreme = true, true, depth
		}
	case k.active:
		k.extreme = max(k.extreme, depth)
		// Even a zero setting needs a measurable change of direction.
		if depth < k.extreme && k.extreme-depth >= m.up[i] {
			k.active, k.extreme = false, depth
		}
	default:
		k.extreme = min(k.extreme, depth)
		if depth > k.extreme && depth-k.extreme >= m.down[i] {
			k.active, k.extreme = true, depth
		}
	}
	return k.active != before
}

func (m *travelModel) sample(frame driver.TravelFrame, precision driver.Precision, transition func(int, bool)) map[int]kbwidget.KeyTravel {
	values := make(map[int]kbwidget.KeyTravel)
	for i, raw := range frame {
		if m.update(i, raw) {
			transition(i, m.keys[i].active)
		}
		if raw != 0 {
			values[i] = kbwidget.KeyTravel{
				Distance:       strconv.FormatFloat(float64(raw)/float64(precision.Scale()), 'f', displayDigits(precision), 64),
				CalculatedDown: m.keys[i].active,
			}
		}
	}
	return values
}
