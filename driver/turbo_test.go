package driver

import (
	"bytes"
	"testing"
	"time"
)

func TestTurboSwitchPreservesOtherModes(t *testing.T) {
	d := &DrunkDeerController{
		packetChan:  make(chan DDPacket, 2),
		packetQueue: make(chan []byte, 1),
		identSig:    make(chan struct{}, 1),
		turboAck:    make(chan []byte, 1),
	}
	identity := make([]byte, 62)
	copy(identity, []byte{2, 0, 1, 0x0b, 4, 3, 0x17})
	identity[14], identity[15] = 1, 1
	identity[17], identity[29] = 1, 1 // RDT and RT Match
	d.wg.Add(1)
	go d.drunkDeerMessageReceiver()
	defer func() {
		close(d.packetChan)
		d.wg.Wait()
	}()
	d.packetChan <- DDPacket{Packet: PACKET_IDENTITY, Data: identity}
	select {
	case <-d.identSig:
	case <-time.After(time.Second):
		t.Fatal("no identity")
	}
	d.SendRapidTriggerTurbo(d.GetIdentity().RapidTrigger, false)
	report := <-d.packetQueue
	d.packetWg.Done()
	want := []byte{0xb5, 0, 0x1e, 1, 0, 0, 1, 0, 1, 0, 2, 1}
	if !bytes.Equal(report[:len(want)], want) {
		t.Fatalf("unexpected switch report: %x", report)
	}
	err := d.sendTurboReport(report, func(p []byte) error {
		d.packetChan <- DDPacket{Packet: PACKET_TURBORT, Data: p[1:]}
		return nil
	}, time.Second)
	if err != nil || d.GetIdentity().Turbo || !d.GetIdentity().RapidTrigger {
		t.Fatalf("switch failed: %v, identity=%+v", err, d.GetIdentity())
	}
}

func TestRefreshIdentityIgnoresCachedModeAndStaleSignal(t *testing.T) {
	d := &DrunkDeerController{
		packetQueue: make(chan []byte),
		packetChan:  make(chan DDPacket),
		identSig:    make(chan struct{}, 1),
	}
	d.identity.Store(&DDKeyboardIdentity{RapidTrigger: false})
	d.identSig <- struct{}{}
	d.wg.Add(1)
	go d.drunkDeerMessageReceiver()
	go func() {
		defer close(d.packetChan)
		report := <-d.packetQueue
		if !bytes.HasPrefix(report, []byte{0xa0, 2, 0}) || len(d.identSig) != 0 {
			t.Error("expected a fresh identity request with no pending signal")
		}
		d.packetWg.Done()
		data := make([]byte, 62)
		copy(data, []byte{2, 0, 1, 0x0b, 3, 1, 20})
		data[15] = 1
		d.packetChan <- DDPacket{Packet: PACKET_IDENTITY, Data: data}
	}()
	id, err := d.RefreshIdentity()
	d.wg.Wait()
	if err != nil || id == nil || !id.RapidTrigger {
		t.Fatalf("readback=%+v err=%v", id, err)
	}
}

func TestTurboRejectsStaleAndMismatchedReplies(t *testing.T) {
	d := &DrunkDeerController{turboAck: make(chan []byte, 1)}
	report := BuildRapidTriggerTurbo(true, false)
	d.turboAck <- report[1:]
	if err := d.sendTurboReport(report, func([]byte) error { return nil }, time.Millisecond); err == nil {
		t.Fatal("accepted a stale acknowledgment")
	}
	for _, response := range [][]byte{BuildRapidTriggerTurbo(true, true), BuildRapidTriggerTurbo(false, false)} {
		err := d.sendTurboReport(report, func([]byte) error {
			d.turboAck <- response[1:]
			return nil
		}, time.Second)
		if err == nil {
			t.Fatalf("accepted mismatched state %x", response)
		}
	}
}
