package driver

import (
	"sync"
	"sync/atomic"

	"github.com/sstallion/go-hid"
)

type DrunkDeerController struct {
	device   *hid.Device
	identity atomic.Pointer[DDKeyboardIdentity]

	actuations  []byte
	downstrokes []byte
	upstrokes   []byte

	turbo        bool
	rapidTrigger bool
	debug        bool

	wg          sync.WaitGroup
	packetWg    sync.WaitGroup
	packetChan  chan DDPacket
	packetQueue chan []byte

	Light *DDLight

	shouldClose  atomic.Bool
	closeOnce    sync.Once
	receiverDone chan struct{}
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
}

type DDKeyboardIdentity struct {
	KeyboardModel string
	KeyboardType  uint8

	FirmwareVersion string
	Turbo           bool
	RapidTrigger    bool
}
