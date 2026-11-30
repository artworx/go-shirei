//go:build linux

package waylandbackend

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"syscall"
	"testing"
	"time"

	"go.hasen.dev/shirei"
	"go.hasen.dev/shirei/internal/wayland/primaryselection"
	"go.hasen.dev/shirei/internal/wayland/wl"
)

// Copy replacement can overlap queued send/cancel events for the old source.
func TestClipboardReplacementEvents(t *testing.T) {
	ctx, peer := controlWire(t)
	oldMgr, oldDevice, oldSource := dataDevMgr, dataDevice, clipboardSource
	oldText, oldSerial := clipboardText, lastSerial
	t.Cleanup(func() {
		dataDevMgr, dataDevice, clipboardSource = oldMgr, oldDevice, oldSource
		clipboardText, lastSerial = oldText, oldSerial
	})
	dataDevMgr, dataDevice, clipboardSource = &wl.DataDeviceManager{}, &wl.DataDevice{}, nil
	ctx.Register(dataDevMgr)
	ctx.Register(dataDevice)
	w := newWindowState(shirei.NewUI())
	leave := enterWindow(w)
	defer leave()
	copyText := func(text string, serial uint32) *wl.DataSource {
		previous := clipboardSource
		lastSerial = serial
		setClipboard(text)
		if previous != nil {
			readControl(t, peer, previous, 1)
		}
		readControl(t, peer, dataDevMgr, 0)
		for range clipMimes {
			readControl(t, peer, clipboardSource, 0)
		}
		selection := readControl(t, peer, dataDevice, 1)
		if binary.LittleEndian.Uint32(selection) != uint32(clipboardSource.Id()) || binary.LittleEndian.Uint32(selection[4:]) != serial {
			t.Fatal("copy does not publish its source and input serial")
		}
		return clipboardSource
	}
	first := copyText("first copy", 10)
	second := copyText("second copy 日本語", 11)
	for _, source := range []*wl.DataSource{first, second} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		mime := clipMimes[0]
		payload := make([]byte, 12+(len(mime)+4)&^3)
		binary.LittleEndian.PutUint32(payload, uint32(source.Id()))
		binary.LittleEndian.PutUint32(payload[4:], uint32(len(payload))<<16|1)
		binary.LittleEndian.PutUint32(payload[8:], uint32(len(mime)+1))
		copy(payload[12:], mime)
		_, _, err = peer.WriteMsgUnix(payload, syscall.UnixRights(int(w.Fd())), nil)
		w.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := ctx.RunTimeout(time.Second); err != nil {
			t.Fatal(err)
		}
		r.SetReadDeadline(time.Now().Add(time.Second))
		got, err := io.ReadAll(r)
		want := "first copy"
		if source == second {
			want = "second copy 日本語"
		}
		if err != nil || string(got) != want {
			t.Fatalf("source sends %q, %v; want %q", got, err, want)
		}
		if source == first {
			first.Dispatch(&wl.Event{Opcode: 2})
			if clipboardSource != second {
				t.Fatal("old cancellation clears the new selection")
			}
		}
	}
	requestPaste()
	if !w.hasPendingPaste || w.pendingPaste != "second copy 日本語" {
		t.Fatal("replacement is unavailable for local paste")
	}
	second.Dispatch(&wl.Event{Opcode: 2})
	readControl(t, peer, second, 1)
	if clipboardSource != nil || clipboardText != "" {
		t.Fatal("current cancellation retains clipboard ownership")
	}
}

func TestPrimaryReplacementAndSelfPaste(t *testing.T) {
	ctx, peer := controlWire(t)
	oldMgr, oldDevice, oldSource, oldText := primaryManager, primaryDevice, primarySource, primaryText
	defer func() {
		primaryManager, primaryDevice, primarySource, primaryText = oldMgr, oldDevice, oldSource, oldText
	}()
	primaryManager, primaryDevice, primarySource = new(primaryselection.Manager), new(primaryselection.Device), nil
	ctx.Register(primaryManager)
	ctx.Register(primaryDevice)
	w := newWindowState(shirei.NewUI())
	leave := enterWindow(w)
	defer leave()
	oldClip := clipboardText
	clipboardText = "explicit"
	defer func() { clipboardText = oldClip }()
	for _, text := range []string{"first", "second"} {
		old := primarySource
		setPrimarySelection(text)
		id := readControl(t, peer, primaryManager, 0)
		if binary.LittleEndian.Uint32(id) != uint32(primarySource.Id()) {
			t.Fatal("invalid create_source new_id")
		}
		for _, mime := range utf8Mimes {
			payload := readControl(t, peer, primarySource, 0)
			if binary.LittleEndian.Uint32(payload) != uint32(len(mime)+1) || string(payload[4:4+len(mime)]) != mime {
				t.Fatal("incorrect offer")
			}
		}
		selection := readControl(t, peer, primaryDevice, 0)
		if binary.LittleEndian.Uint32(selection) != uint32(primarySource.Id()) || binary.LittleEndian.Uint32(selection[4:]) != lastSerial {
			t.Fatal("incorrect set_selection")
		}
		if old != nil {
			readControl(t, peer, old, 1)
			old.Dispatch(&wl.Event{Opcode: 1})
		}
	}
	requestPrimaryPaste()
	injectPendingPaste()
	if shirei.GetFrameInput().PrimaryText != "second" || shirei.GetFrameInput().Text != "" {
		t.Fatal("incorrect self-paste")
	}
	src := primarySource
	src.Dispatch(&wl.Event{Opcode: 1})
	readControl(t, peer, src, 1)
	if primarySource != nil || primaryText != "" || clipboardText != "explicit" {
		t.Fatal("incorrect selection cancellation")
	}
}

func TestPrimaryExternalOffer(t *testing.T) {
	ctx, peer := controlWire(t)
	oldMgr, oldSeat, oldDev, oldOffer, oldSource := primaryManager, seat, primaryDevice, currentPrimaryOffer, primarySource
	defer func() {
		primaryManager, seat, primaryDevice, currentPrimaryOffer, primarySource = oldMgr, oldSeat, oldDev, oldOffer, oldSource
	}()
	primaryManager, seat, primaryDevice, currentPrimaryOffer, primarySource = new(primaryselection.Manager), new(wl.Seat), nil, nil, nil
	ctx.Register(primaryManager)
	ctx.Register(seat)
	ensurePrimarySelectionDevice()
	data := readControl(t, peer, primaryManager, 1)
	if binary.LittleEndian.Uint32(data) != uint32(primaryDevice.Id()) || binary.LittleEndian.Uint32(data[4:]) != uint32(seat.Id()) {
		t.Fatal("invalid get_device")
	}
	id := []byte{42, 0, 0, 255}
	primaryDevice.Dispatch(&wl.Event{Opcode: 0, Data: id})
	offer := ctx.LookupProxy(0xff00002a).(*primaryselection.Offer)
	offer.Dispatch(&wl.Event{Data: []byte{11, 0, 0, 0, 't', 'e', 'x', 't', '/', 'p', 'l', 'a', 'i', 'n', 0, 0}})
	primaryDevice.Dispatch(&wl.Event{Opcode: 1, Data: id})
	w := newWindowState(shirei.NewUI())
	leave := enterWindow(w)
	defer leave()
	// Answer receive on the wire with only text/plain advertised.
	done := make(chan error, 1)
	go func() {
		data, oob := make([]byte, 64), make([]byte, 64)
		peer.SetReadDeadline(time.Now().Add(time.Second))
		n, c, _, _, err := peer.ReadMsgUnix(data, oob)
		if err != nil {
			done <- err
			return
		}
		if n != 24 || binary.LittleEndian.Uint32(data) != uint32(offer.Id()) || binary.LittleEndian.Uint32(data[4:]) != 24<<16 || string(data[12:22]) != "text/plain" {
			done <- fmt.Errorf("unexpected receive %x", data[:n])
			return
		}
		msgs, err := syscall.ParseSocketControlMessage(oob[:c])
		if err != nil || len(msgs) != 1 {
			done <- fmt.Errorf("invalid ancillary data %x", oob[:c])
			return
		}
		fds, err := syscall.ParseUnixRights(&msgs[0])
		if err != nil || len(fds) != 1 {
			done <- fmt.Errorf("invalid receive fd")
			return
		}
		f := os.NewFile(uintptr(fds[0]), "test-primary")
		_, err = f.WriteString("external")
		f.Close()
		done <- err
	}()
	requestPrimaryPaste()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if w.pendingPrimary != "external" {
		t.Fatalf("paste=%q", w.pendingPrimary)
	}
	primaryDevice.Dispatch(&wl.Event{Opcode: 1, Data: make([]byte, 4)})
	readControl(t, peer, offer, 1)
	if currentPrimaryOffer != nil {
		t.Fatal("null selection retained offer")
	}
}
