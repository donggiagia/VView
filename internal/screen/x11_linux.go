package screen

import (
	"fmt"
	"image"
	"time"

	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/shm"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
	"golang.org/x/sys/unix"

	"vview/internal/x11"
)

// x captures an X11 desktop. The server writes pictures into memory shared
// with it (MIT-SHM); without that they come over the connection.
type x struct {
	c       *x11.Conn
	mons    []Monitor
	cur     int
	checked time.Time

	useShm, useRandr, useFixes bool

	seg  shm.Seg
	mem  []byte
	out  *image.RGBA
	last struct {
		serial uint32
		css    string
	}
}

// New captures the real desktop.
func New() (Source, error) {
	c, err := x11.Open()
	if err != nil {
		return nil, err
	}
	s := &x{c: c}
	if err := s.format(); err != nil {
		c.Close()
		return nil, err
	}
	if shm.Init(c.Conn) == nil {
		_, err := shm.QueryVersion(c.Conn).Reply()
		s.useShm = err == nil
	}
	if randr.Init(c.Conn) == nil {
		v, err := randr.QueryVersion(c.Conn, 1, 5).Reply()
		s.useRandr = err == nil && (v.MajorVersion > 1 || v.MinorVersion >= 5)
	}
	if xfixes.Init(c.Conn) == nil {
		_, err := xfixes.QueryVersion(c.Conn, 5, 0).Reply()
		s.useFixes = err == nil
	}
	s.refresh()
	s.Select(-1)
	return s, nil
}

// format makes sure pixels are laid out the one way every present-day X
// server has them on a PC: 32 bits, blue first.
func (s *x) format() error {
	for _, f := range s.c.Setup.PixmapFormats {
		if f.Depth == s.c.Screen.RootDepth && f.BitsPerPixel != 32 {
			return fmt.Errorf("a screen with %d bits per pixel is not supported", f.BitsPerPixel)
		}
	}
	for _, d := range s.c.Screen.AllowedDepths {
		for _, v := range d.Visuals {
			if v.VisualId == s.c.Screen.RootVisual && (v.RedMask != 0xff0000 || v.GreenMask != 0xff00 || v.BlueMask != 0xff) {
				return fmt.Errorf("odd pixel layout %x %x %x", v.RedMask, v.GreenMask, v.BlueMask)
			}
		}
	}
	return nil
}

func (s *x) list() ([]Monitor, error) {
	g, err := xproto.GetGeometry(s.c.Conn, xproto.Drawable(s.c.Screen.Root)).Reply()
	if err != nil {
		return nil, err
	}
	whole := Monitor{W: int(g.Width), H: int(g.Height), Primary: true}
	if !s.useRandr {
		return []Monitor{whole}, nil
	}
	r, err := randr.GetMonitors(s.c.Conn, s.c.Screen.Root, true).Reply()
	if err != nil {
		return []Monitor{whole}, nil
	}
	var ms []Monitor
	first := false
	for _, m := range r.Monitors {
		n := Monitor{X: int(m.X), Y: int(m.Y), W: int(m.Width), H: int(m.Height), Primary: m.Primary && !first}
		// Asking for pixels outside the screen is an error, and there is a
		// moment while displays change when a monitor reaches out of it.
		if n.X < 0 || n.Y < 0 || n.W <= 0 || n.H <= 0 || n.X+n.W > whole.W || n.Y+n.H > whole.H {
			continue
		}
		first = first || n.Primary
		ms = append(ms, n)
	}
	if len(ms) == 0 {
		return []Monitor{whole}, nil
	}
	if !first {
		ms[0].Primary = true
	}
	return withAll(ms), nil
}

func (s *x) refresh() {
	s.checked = time.Now()
	ms, err := s.list()
	if err != nil {
		if len(s.mons) == 0 {
			s.mons = []Monitor{{W: int(s.c.Screen.WidthInPixels), H: int(s.c.Screen.HeightInPixels), Primary: true}}
		}
		return
	}
	was := Monitor{}
	if s.cur < len(s.mons) {
		was = s.mons[s.cur]
	}
	s.mons = ms
	if s.cur >= len(ms) {
		s.Select(-1)
	} else if ms[s.cur] != was {
		s.free()
	}
}

func (s *x) Monitors() []Monitor { return append([]Monitor(nil), s.mons...) }

func (s *x) Select(i int) {
	if i < 0 || i >= len(s.mons) {
		i = 0
		for j, m := range s.mons {
			if m.Primary {
				i = j
			}
		}
	}
	s.cur = i
	s.free()
}

func (s *x) Current() (int, Monitor) { return s.cur, s.mons[s.cur] }

func (s *x) free() {
	if s.mem != nil {
		shm.Detach(s.c.Conn, s.seg)
		unix.SysvShmDetach(s.mem)
	}
	s.mem, s.out = nil, nil
}

func (s *x) Close() { s.free(); s.c.Close() }

func (s *x) alloc(m Monitor) error {
	if m.W <= 0 || m.H <= 0 || m.W > maxDim || m.H > maxDim {
		return fmt.Errorf("odd monitor size %dx%d", m.W, m.H)
	}
	s.out = image.NewRGBA(image.Rect(0, 0, m.W, m.H))
	if s.useShm && !s.share(m.W*m.H*4) {
		s.useShm = false // a server on another machine, for one
	}
	return nil
}

func (s *x) share(size int) bool {
	id, err := unix.SysvShmGet(unix.IPC_PRIVATE, size, unix.IPC_CREAT|0o600)
	if err != nil {
		return false
	}
	// Marked for deletion once attached, so that nothing is left behind
	// however this ends.
	defer unix.SysvShmCtl(id, unix.IPC_RMID, nil)
	mem, err := unix.SysvShmAttach(id, 0, 0)
	if err != nil {
		return false
	}
	seg, err := shm.NewSegId(s.c.Conn)
	if err == nil {
		err = shm.AttachChecked(s.c.Conn, seg, uint32(id), false).Check()
	}
	if err != nil {
		unix.SysvShmDetach(mem)
		return false
	}
	s.mem, s.seg = mem, seg
	return true
}

func (s *x) Grab() (*image.RGBA, error) {
	if time.Since(s.checked) > time.Second {
		s.refresh()
	}
	m := s.mons[s.cur]
	if s.out == nil {
		if err := s.alloc(m); err != nil {
			return nil, err
		}
	}
	root := xproto.Drawable(s.c.Screen.Root)
	if s.mem != nil {
		if _, err := shm.GetImage(s.c.Conn, root, int16(m.X), int16(m.Y), uint16(m.W), uint16(m.H), ^uint32(0),
			xproto.ImageFormatZPixmap, s.seg, 0).Reply(); err != nil {
			s.checked = time.Time{} // most likely the screen has just changed
			return nil, ErrBlocked
		}
		fromBGRX(s.out.Pix, s.mem)
		return s.out, nil
	}
	const rows = 128 // replies are kept to a few megabytes
	for y := 0; y < m.H; y += rows {
		h := min(rows, m.H-y)
		r, err := xproto.GetImage(s.c.Conn, xproto.ImageFormatZPixmap, root, int16(m.X), int16(m.Y+y), uint16(m.W), uint16(h), ^uint32(0)).Reply()
		if err != nil {
			s.checked = time.Time{}
			return nil, ErrBlocked
		}
		fromBGRX(s.out.Pix[y*s.out.Stride:], r.Data)
	}
	return s.out, nil
}

func (s *x) Cursor() string {
	if !s.useFixes {
		return "default"
	}
	r, err := xfixes.GetCursorImageAndName(s.c.Conn).Reply()
	if err != nil {
		return "default"
	}
	if r.CursorSerial != s.last.serial || s.last.css == "" {
		s.last.serial, s.last.css = r.CursorSerial, cssCursor(r.Name)
	}
	return s.last.css
}

// Detail says how pictures are taken, for a check of the system.
func (s *x) Detail() string {
	return fmt.Sprintf("shared memory %v, RandR %v, XFixes %v", s.useShm, s.useRandr, s.useFixes)
}
