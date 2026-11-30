// Package primaryselection implements version 1 of the Wayland primary selection protocol.
package primaryselection

import "go.hasen.dev/shirei/internal/wayland/wl"

const Interface = "zwp_primary_selection_device_manager_v1"

type Manager struct{ wl.BaseProxy }

func (*Manager) Dispatch(*wl.Event) {}

func Bind(reg *wl.Registry, name uint32) (*Manager, error) {
	m := new(Manager)
	reg.Context().Register(m)
	if err := reg.Bind(name, Interface, 1, m); err != nil {
		m.Unregister()
		return nil, err
	}
	return m, nil
}

func (m *Manager) CreateSource() (*Source, error) {
	s := new(Source)
	m.Context().Register(s)
	if err := m.Context().SendRequest(m, 0, s); err != nil {
		s.Unregister()
		return nil, err
	}
	return s, nil
}

func (m *Manager) GetDevice(seat *wl.Seat) (*Device, error) {
	d := new(Device)
	m.Context().Register(d)
	if err := m.Context().SendRequest(m, 1, d, seat); err != nil {
		d.Unregister()
		return nil, err
	}
	return d, nil
}

func (m *Manager) Destroy() error { return m.Context().SendRequest(m, 2) }

type Device struct {
	wl.BaseProxy
	OnSelection func(*Offer)
}

func (d *Device) SetSelection(s *Source, serial uint32) error {
	return d.Context().SendRequest(d, 0, s, serial)
}

func (d *Device) Destroy() error { return d.Context().SendRequest(d, 1) }
func (d *Device) Dispatch(e *wl.Event) {
	switch e.Opcode {
	case 0:
		e.NewId(new(Offer), d.Context())
	case 1:
		d.OnSelection(wl.SafeCast[*Offer](e.Proxy(d.Context())))
	}
}

type Source struct {
	wl.BaseProxy
	OnSend      func(string, uintptr)
	OnCancelled func()
}

func (s *Source) Offer(mime string) error { return s.Context().SendRequest(s, 0, mime) }
func (s *Source) Destroy() error          { return s.Context().SendRequest(s, 1) }
func (s *Source) Dispatch(e *wl.Event) {
	switch e.Opcode {
	case 0:
		mime := e.String()
		fd, err := e.FD()
		if err == nil {
			s.OnSend(mime, fd)
		}
	case 1:
		s.OnCancelled()
	}
}

type Offer struct {
	wl.BaseProxy
	Mimes []string
}

func (o *Offer) Receive(mime string, fd uintptr) error {
	return o.Context().SendRequest(o, 0, mime, fd)
}

func (o *Offer) Destroy() error {
	err := o.Context().SendRequest(o, 1)
	o.Unregister()
	return err
}
func (o *Offer) Dispatch(e *wl.Event) {
	if e.Opcode == 0 {
		o.Mimes = append(o.Mimes, e.String())
	}
}
