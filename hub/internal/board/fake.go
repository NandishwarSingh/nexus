package board

import (
	"bytes"
	"crypto/mlkem"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"sync"
	"time"
)

// Fake is a board made of software, for the tests of everything around the real one.
type Fake struct {
	mu   sync.Mutex
	key  *mlkem.DecapsulationKey768
	away bool
	// Noise is put on the line before every answer. Drop loses that many answers.
	Noise []byte
	Drop  int
}

func NewFake() (*Fake, *Board) {
	k, err := mlkem.GenerateKey768()
	if err != nil {
		panic(err)
	}
	f := &Fake{key: k}
	return f, &Board{dial: func() (port, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.away {
			return nil, ErrAway
		}
		return &fakePort{f: f}, nil
	}}
}

// Pull takes the board out, or puts it back.
func (f *Fake) Pull(out bool) { f.mu.Lock(); f.away = out; f.mu.Unlock() }

type fakePort struct {
	f    *Fake
	out  bytes.Buffer
	wait time.Duration
}

func (p *fakePort) SetReadTimeout(d time.Duration) error { p.wait = d; return nil }
func (p *fakePort) ResetInputBuffer() error              { p.out.Reset(); return nil }
func (p *fakePort) Close() error                         { return nil }
func (p *fakePort) Read(b []byte) (int, error) {
	if p.out.Len() == 0 {
		time.Sleep(min(p.wait, 5*time.Millisecond))
		return 0, nil
	}
	return p.out.Read(b[:min(len(b), 100)])
}

func (p *fakePort) Write(b []byte) (int, error) {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	if p.f.away {
		return 0, errors.New("the port is gone")
	}
	n := len(b)
	if n < 10 || crc32.ChecksumIEEE(b[2:n-4]) != binary.LittleEndian.Uint32(b[n-4:]) {
		return n, nil
	}
	if p.f.Drop > 0 {
		p.f.Drop--
		return n, nil
	}
	body, out := b[6:n-4], []byte{0}
	pub := p.f.key.EncapsulationKey().Bytes()
	switch b[2] {
	case hello:
		name, _ := hex.DecodeString(nameOf(pub))
		out = append(append(out, version, 0), name...)
	case public:
		out = append(out, pub...)
	case open:
		k, err := p.f.key.Decapsulate(body)
		if err != nil {
			out = []byte{2}
			break
		}
		out = append(out, k...)
	default:
		out = []byte{1}
	}
	p.out.Write(p.f.Noise)
	p.out.Write(frame(b[2]|0x80, b[3], out))
	return n, nil
}
