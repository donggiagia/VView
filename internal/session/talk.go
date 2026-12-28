package session

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"vview/internal/files"
)

// Item is a line in the conversation: a message or a file.
type Item struct {
	ID    int64  `json:"id"`
	Mine  bool   `json:"mine"` // sent from this machine
	Text  string `json:"text,omitempty"`
	Name  string `json:"name,omitempty"` // of a file
	Size  int64  `json:"size"`
	Done  int64  `json:"done"`
	State string `json:"state,omitempty"` // of a file
	Err   string `json:"err,omitempty"`
	Path  string `json:"-"` // of a file received
}

// Answer is what the user decided about a file. Without a Path it is refused.
type Answer struct {
	Path    string
	Replace bool // the file at Path may be overwritten
	Rest    bool // do the same with the files that follow, in the same folder
}

// States of a file.
const (
	FileWaiting = "wait"
	FileAsking  = "ask" // the receiving user has yet to agree
	FileMoving  = "run"
	FileDone    = "ok"
	FileFailed  = "fail"
	FileStopped = "stop"
)

// MaxChat is the longest message, in characters.
const MaxChat = 4000

// Errors shown next to a file or message.
var (
	ErrNoSession  = errors.New("Không có phiên điều khiển nào")
	ErrTooLong    = errors.New("Tin nhắn quá dài")
	ErrOldPeer    = errors.New("Máy kia cần VView bản mới hơn")
	errStopped    = errors.New("Đã hủy")
	errNoSpace    = errors.New("Máy nhận không đủ chỗ trống")
	errCannotSave = errors.New("Máy nhận không lưu được file")
	errDeclined   = errors.New("Người nhận không nhận file")
	errDamaged    = errors.New("File bị hỏng trên đường truyền")
	errRead       = errors.New("Không đọc được file")
)

// A file crosses the "file" channel as an offer, a yes, its bytes, an end
// with a checksum and a receipt. A chunk's first byte tells control from data.
const (
	chunkCtl  = 0
	chunkData = 1 // then the transfer's number, 4 bytes

	// Little is queued, so that a file does not hold up the mouse.
	queueHigh = 256 << 10
	queueLow  = 64 << 10
)

type fileMsg struct {
	T    string `json:"t"`
	N    uint32 `json:"n"` // number given by the sender
	Name string `json:"name,omitempty"`
	Size int64  `json:"size,omitempty"`
	Sum  []byte `json:"sum,omitempty"`
	Err  string `json:"err,omitempty"`
}

const (
	fmOffer = "offer" // sender: Name, Size
	fmYes   = "yes"   // receiver: go on
	fmEnd   = "end"   // sender: Sum
	fmGot   = "got"   // receiver: saved
	fmStop  = "stop"  // sender: Err
	fmNo    = "no"    // receiver: Err
)

// maxFilesPerMinute keeps the other machine from filling a folder with files.
const maxFilesPerMinute = 100

var lastItem atomic.Int64

// talk is the chat and file side of a session, the same on both machines.
type talk struct {
	ctx  context.Context
	say  func(Ctl) error
	on   func(Item)
	save func(context.Context, Item) Answer
	turn chan struct{} // held by the file being sent
	open chan struct{} // closed once the channel works
	room chan struct{}

	mu   sync.Mutex
	dc   *webrtc.DataChannel
	last uint32
	out  *outgoing
	stop map[int64]context.CancelCauseFunc // files being sent or waiting to be

	inMu sync.Mutex
	in   *arriving
	got  []time.Time // when the latest files began
	rest *Answer     // what to do without asking
}

type outgoing struct {
	n     uint32
	reply chan fileMsg
}

type arriving struct {
	n     uint32
	item  Item
	ask   context.CancelFunc // while the user is being asked
	f     *files.Incoming    // once agreed to
	sum   hash.Hash
	shown time.Time
}

func newTalk(ctx context.Context, say func(Ctl) error, on func(Item), save func(context.Context, Item) Answer) *talk {
	if on == nil {
		on = func(Item) {}
	}
	if save == nil {
		save = func(context.Context, Item) Answer { return Answer{} }
	}
	t := &talk{ctx: ctx, say: say, on: on, save: save, turn: make(chan struct{}, 1), open: make(chan struct{}),
		room: make(chan struct{}, 1), stop: map[int64]context.CancelCauseFunc{}}
	context.AfterFunc(ctx, func() {
		t.inMu.Lock()
		defer t.inMu.Unlock()
		t.drop(FileFailed, ErrLost)
	})
	return t
}

// use attaches the channel that files travel on.
func (t *talk) use(dc *webrtc.DataChannel) {
	t.mu.Lock()
	t.dc = dc
	t.mu.Unlock()
	dc.SetBufferedAmountLowThreshold(queueLow)
	dc.OnBufferedAmountLow(func() {
		select {
		case t.room <- struct{}{}:
		default:
		}
	})
	dc.OnMessage(func(m webrtc.DataChannelMessage) { t.receive(m.Data) })
	dc.OnOpen(func() { close(t.open) })
}

func (t *talk) chat(text string) error {
	if text == "" {
		return nil
	}
	if len([]rune(text)) > MaxChat {
		return ErrTooLong
	}
	t.mu.Lock()
	old := t.dc == nil // it would drop the message without a word
	t.mu.Unlock()
	if old {
		return ErrOldPeer
	}
	if err := t.say(Ctl{T: CChat, S: text}); err != nil {
		return ErrLost
	}
	t.on(Item{ID: lastItem.Add(1), Mine: true, Text: text})
	return nil
}

func (t *talk) heard(text string) {
	if r := []rune(text); len(r) > MaxChat {
		text = string(r[:MaxChat])
	}
	if text != "" {
		t.on(Item{ID: lastItem.Add(1), Text: text})
	}
}

func (t *talk) put(m fileMsg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	t.mu.Lock()
	dc := t.dc
	t.mu.Unlock()
	if dc == nil {
		return ErrOldPeer
	}
	return dc.Send(append([]byte{chunkCtl}, b...))
}

// send delivers size bytes of r as a file and returns once the other side has
// saved it. Files go one at a time; more wait their turn.
func (t *talk) send(ctx context.Context, name string, size int64, r io.Reader) (err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(t.ctx, func() { cancel(ErrLost) })()
	it := Item{ID: lastItem.Add(1), Mine: true, Name: files.CleanName(name), Size: size, State: FileWaiting}
	t.mu.Lock()
	t.stop[it.ID] = cancel
	t.mu.Unlock()
	t.on(it)
	defer func() {
		t.mu.Lock()
		delete(t.stop, it.ID)
		t.mu.Unlock()
		it.State = FileDone
		if err != nil {
			it.State, it.Err = FileFailed, err.Error()
			if errors.Is(err, errStopped) {
				it.State = FileStopped
			}
		}
		t.on(it)
	}()
	why := func() error {
		if c := context.Cause(ctx); !errors.Is(c, context.Canceled) {
			return c
		}
		return errStopped // the page went away or gave up
	}

	select {
	case t.turn <- struct{}{}:
		defer func() { <-t.turn }()
	case <-ctx.Done():
		return why()
	}
	select {
	case <-t.open:
	case <-ctx.Done():
		return why()
	case <-time.After(10 * time.Second):
		return ErrOldPeer
	}
	t.mu.Lock()
	t.last++
	o := &outgoing{n: t.last, reply: make(chan fileMsg, 4)}
	t.out = o
	dc := t.dc
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.out = nil
		t.mu.Unlock()
	}()
	answer := func(want string) error {
		select {
		case <-ctx.Done():
			t.put(fileMsg{T: fmStop, N: o.n})
			return why()
		case m := <-o.reply:
			return refusal(m, want)
		}
	}
	if err = t.put(fileMsg{T: fmOffer, N: o.n, Name: it.Name, Size: size}); err != nil {
		return ErrLost
	}
	it.State = FileAsking
	t.on(it)
	if err = answer(fmYes); err != nil {
		return err
	}

	it.State = FileMoving
	t.on(it)
	shown := time.Now()
	sum := sha256.New()
	buf := make([]byte, 5+chunk)
	buf[0] = chunkData
	binary.BigEndian.PutUint32(buf[1:], o.n)
	for it.Done < size {
		want := int(min(size-it.Done, chunk))
		if _, err := io.ReadFull(r, buf[5:5+want]); err != nil {
			t.put(fileMsg{T: fmStop, N: o.n})
			if ctx.Err() != nil {
				return why()
			}
			return errRead
		}
		for dc.BufferedAmount() > queueHigh {
			select {
			case <-t.room:
			case <-time.After(time.Second): // in case the signal came just before
			case <-ctx.Done():
				t.put(fileMsg{T: fmStop, N: o.n})
				return why()
			}
		}
		select {
		case m := <-o.reply:
			return refusal(m, "")
		case <-ctx.Done():
			t.put(fileMsg{T: fmStop, N: o.n})
			return why()
		default:
		}
		sum.Write(buf[5 : 5+want])
		if dc.Send(append([]byte(nil), buf[:5+want]...)) != nil {
			return ErrLost
		}
		it.Done += int64(want)
		if time.Since(shown) > 200*time.Millisecond {
			shown = time.Now()
			t.on(it)
		}
	}
	if t.put(fileMsg{T: fmEnd, N: o.n, Sum: sum.Sum(nil)}) != nil {
		return ErrLost
	}
	return answer(fmGot)
}

func refusal(m fileMsg, want string) error {
	switch {
	case m.T == fmNo && m.Err != "":
		return errors.New(m.Err)
	case m.T == fmNo:
		return errStopped
	case m.T != want:
		return errDamaged
	}
	return nil
}

// cancel stops a file going either way.
func (t *talk) cancel(id int64) {
	t.mu.Lock()
	c := t.stop[id]
	t.mu.Unlock()
	if c != nil {
		c(errStopped)
		return
	}
	t.inMu.Lock()
	defer t.inMu.Unlock()
	if t.in != nil && t.in.item.ID == id {
		t.put(fileMsg{T: fmNo, N: t.in.n})
		t.drop(FileStopped, errStopped)
	}
}

// receive handles one chunk. The channel waits for it, and that is what slows
// the sender down when this disk is slower than the network.
func (t *talk) receive(b []byte) {
	if len(b) == 0 {
		return
	}
	if b[0] == chunkData {
		t.inMu.Lock()
		defer t.inMu.Unlock()
		if in := t.in; in != nil && len(b) > 5 && binary.BigEndian.Uint32(b[1:]) == in.n {
			t.store(in, b[5:])
		}
		return
	}
	var m fileMsg
	if b[0] != chunkCtl || json.Unmarshal(b[1:], &m) != nil {
		return
	}
	switch m.T {
	case fmYes, fmGot, fmNo:
		t.mu.Lock()
		o := t.out
		t.mu.Unlock()
		if o != nil && o.n == m.N {
			select {
			case o.reply <- m:
			default:
			}
		}
		return
	}
	t.inMu.Lock()
	defer t.inMu.Unlock()
	switch m.T {
	case fmOffer:
		t.offered(m)
	case fmEnd:
		if in := t.in; in != nil && in.n == m.N {
			t.finish(in, m.Sum)
		}
	case fmStop:
		if t.in != nil && t.in.n == m.N {
			t.drop(FileStopped, errStopped)
		}
	}
}

func (t *talk) offered(m fileMsg) {
	for len(t.got) > 0 && time.Since(t.got[0]) > time.Minute {
		t.got = t.got[1:]
	}
	if t.in != nil || m.Size < 0 || t.ctx.Err() != nil || len(t.got) >= maxFilesPerMinute {
		t.put(fileMsg{T: fmNo, N: m.N, Err: errCannotSave.Error()})
		return
	}
	in := &arriving{n: m.N, sum: sha256.New(), shown: time.Now(),
		item: Item{ID: lastItem.Add(1), Name: files.CleanName(m.Name), Size: m.Size, State: FileAsking}}
	t.in = in
	t.got = append(t.got, in.shown)
	if t.rest != nil {
		a := Answer{}
		if t.rest.Path != "" {
			a.Path = filepath.Join(filepath.Dir(t.rest.Path), in.item.Name)
		}
		t.answered(in, a)
		return
	}
	ctx, cancel := context.WithCancel(t.ctx)
	in.ask = cancel
	t.on(in.item)
	go func() {
		defer cancel()
		a := t.save(ctx, in.item)
		t.inMu.Lock()
		defer t.inMu.Unlock()
		if t.in != in {
			return // withdrawn meanwhile
		}
		if a.Rest {
			t.rest = &a
		}
		t.answered(in, a)
	}()
}

// answered goes on once it is known what the user wants. inMu is held.
func (t *talk) answered(in *arriving, a Answer) {
	if a.Path == "" {
		t.refuse(errDeclined)
		return
	}
	if free, err := files.Free(filepath.Dir(a.Path)); err == nil && free-(100<<20) < in.item.Size {
		t.refuse(errNoSpace)
		return
	}
	var err error
	if in.f, err = files.Create(a.Path, a.Replace); err != nil {
		logf("receive a file: %v", bare(err))
		t.refuse(errCannotSave)
		return
	}
	in.item.State = FileMoving
	t.on(in.item)
	t.put(fileMsg{T: fmYes, N: in.n})
}

func (t *talk) store(in *arriving, b []byte) {
	if in.f == nil || in.item.Done+int64(len(b)) > in.item.Size {
		t.refuse(errDamaged)
		return
	}
	if _, err := in.f.Write(b); err != nil {
		logf("receive a file: %v", bare(err))
		t.refuse(errCannotSave)
		return
	}
	in.sum.Write(b)
	in.item.Done += int64(len(b))
	if time.Since(in.shown) > 200*time.Millisecond {
		in.shown = time.Now()
		t.on(in.item)
	}
}

func (t *talk) finish(in *arriving, sum []byte) {
	if in.f == nil || in.item.Done != in.item.Size || string(sum) != string(in.sum.Sum(nil)) {
		t.refuse(errDamaged)
		return
	}
	path, err := in.f.Commit()
	in.f = nil
	if err != nil {
		logf("receive a file: %v", bare(err))
		t.refuse(errCannotSave)
		return
	}
	t.in = nil
	in.item.State, in.item.Name, in.item.Path = FileDone, filepath.Base(path), path
	t.on(in.item)
	t.put(fileMsg{T: fmGot, N: in.n})
}

func (t *talk) refuse(why error) {
	t.put(fileMsg{T: fmNo, N: t.in.n, Err: why.Error()})
	t.drop(FileFailed, why)
}

// drop forgets the file being received. inMu is held.
func (t *talk) drop(state string, why error) {
	in := t.in
	if in == nil {
		return
	}
	t.in = nil
	if in.ask != nil {
		in.ask()
	}
	if in.f != nil {
		in.f.Abort()
	}
	in.item.State, in.item.Err = state, why.Error()
	t.on(in.item)
}
