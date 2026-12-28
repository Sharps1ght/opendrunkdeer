package driver

import (
	"sync"
	"sync/atomic"

	"github.com/sstallion/go-hid"
)

var packetPool = sync.Pool{
	New: func() any {
		return make([]byte, 63)
	},
}

var reportPool = sync.Pool{
	New: func() any {
		return make([]byte, 64)
	},
}

type DrunkDeerController struct {
	device   *hid.Device
	identity atomic.Pointer[DDKeyboardIdentity]
	identSig chan struct{}

	actuations  []byte
	downstrokes []byte
	upstrokes   []byte

	debug atomic.Bool

	mu             sync.Mutex
	wg             sync.WaitGroup
	packetWg       sync.WaitGroup
	packetChan     chan DDPacket
	packetQueue    chan []byte
	remapAck       chan struct{}
	turboAck       chan []byte
	performanceAck chan []byte
	tracking       chan []byte
	readFailed     chan struct{}
	readErr        error // published by closing readFailed
	writeErr       error // reporter's first failure; read after packetWg.Wait

	Light *DDLight

	stop      chan struct{}
	closeOnce sync.Once
}

type DDPacket struct {
	Packet uint8
	Data   []byte
}

type DDLight struct {
	Direction    byte
	Speed        byte
	Sequence     byte
	Brightness   byte
	Color        byte
	Colors       map[int][3]byte // per-key custom colors (key index → RGB)
	DefaultColor [3]byte         // fallback color for unset keys in custom mode

	TurboDefaultColor [3]byte // uniform color for turbo custom mode (no per-key)
}

type DDKeyboardIdentity struct {
	KeyboardModel string
	KeyboardType  int
	Precision     Precision

	FirmwareVersion string
	Turbo           bool
	RapidTrigger    bool
	LW              bool
	RDT             bool
	RTMatch         bool
}
