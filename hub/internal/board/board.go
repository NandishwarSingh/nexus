// Package board talks to the FPGA board that holds the everyday key.
//
// The board has an ML-KEM-768 key that it made itself. The hub locks something with the
// public half once, and keeps the capsule that comes out. Later the board turns that capsule
// back into the same 32 bytes, and nobody without the board can.
package board

import (
	"context"
	"crypto/mlkem"
	"crypto/sha3"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"sync"
	"time"

	"go.bug.st/serial"
)

const (
	Baud = 1_000_000

	hello    = 1
	public   = 2
	open     = 3
	keys     = 16
	openWith = 17

	version = 1
	most    = 1 + mlkem.EncapsulationKeySize768 + 2400
)

var (
	ErrAway   = errors.New("the board isn't plugged in")
	ErrSilent = errors.New("the board doesn't answer")
	ErrOther  = errors.New("that's a different board")
	ErrTest   = errors.New("the board holds the public test key, so it can't lock anything")
)

// testName is the name of the key every freshly built design has. It's in the source, so it's no secret.
var testName = func() string {
	seed := make([]byte, 64)
	for k := range seed {
		seed[k] = byte(k)
	}
	n, err := NameOfSeed(seed)
	if err != nil {
		panic(err)
	}
	return n
}()

// NameOfSeed is the name a board gives itself when it holds seed.
func NameOfSeed(seed []byte) (string, error) {
	dk, err := mlkem.NewDecapsulationKey768(seed)
	if err != nil {
		return "", err
	}
	return nameOf(dk.EncapsulationKey().Bytes()), nil
}

func nameOf(pub []byte) string { h := sha3.Sum256(pub); return hex.EncodeToString(h[:]) }

type Info struct {
	Name string // the hash of its public key
	Test bool   // it holds the public test key, or runs the program for test vectors
}

// Board is one serial port with the board behind it. It's safe to use from several places at once.
type Board struct {
	Port string
	mu   sync.Mutex
	seq  byte
	dial func() (port, error) // for tests, which have no board
	slow time.Duration        // how many times slower than the real board it is, for the simulator
}

type port interface {
	io.ReadWriteCloser
	SetReadTimeout(time.Duration) error
	ResetInputBuffer() error
}

func (b *Board) connect() (port, error) {
	if b.dial != nil {
		return b.dial()
	}
	if !b.Here() {
		return nil, ErrAway
	}
	p, err := serial.Open(b.Port, &serial.Mode{BaudRate: Baud})
	if err != nil {
		return nil, fmt.Errorf("the board's port: %w", err)
	}
	return p, nil
}

// Here says if the board is plugged in, without talking to it.
func (b *Board) Here() bool {
	if b == nil {
		return false
	}
	if b.dial != nil {
		p, err := b.dial()
		return err == nil && p.Close() == nil
	}
	_, err := os.Stat(b.Port)
	return err == nil
}

// ask sends one question and waits for its answer. It opens the port each time, so pulling
// the board and putting it back needs nothing else.
func (b *Board) ask(ctx context.Context, kind byte, body []byte, wait time.Duration) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, err := b.connect()
	if err != nil {
		return nil, err
	}
	defer p.Close()
	var last error
	for range 3 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b.seq++
		_ = p.ResetInputBuffer()
		if _, err := p.Write(frame(kind, b.seq, body)); err != nil {
			return nil, errors.Join(ErrAway, err)
		}
		var out []byte
		if out, last = answer(p, kind|0x80, b.seq, time.Now().Add(wait*max(b.slow, 1))); last == nil {
			switch {
			case len(out) == 0:
				last = errors.New("an empty answer")
			case out[0] != 0:
				return nil, fmt.Errorf("the board said no, code %d", out[0])
			default:
				return out[1:], nil
			}
		}
		// A program that was in the middle of a broken message gives up on it after 20 ms.
		time.Sleep(40 * time.Millisecond * max(b.slow, 1))
	}
	return nil, errors.Join(ErrSilent, last)
}

func frame(kind, seq byte, body []byte) []byte {
	f := append(make([]byte, 0, len(body)+10), 'N', 'X', kind, seq)
	f = binary.LittleEndian.AppendUint16(f, uint16(len(body)))
	f = append(f, body...)
	return binary.LittleEndian.AppendUint32(f, crc32.ChecksumIEEE(f[2:]))
}

// whole says if b starts with a complete message that arrived unharmed.
func whole(b []byte) bool {
	if len(b) < 10 || b[0] != 'N' || b[1] != 'X' {
		return false
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	return n <= most && len(b) >= n+10 && crc32.ChecksumIEEE(b[2:n+6]) == binary.LittleEndian.Uint32(b[n+6:])
}

// answer reads until it has the whole answer it waits for. Anything else on the line is skipped.
func answer(p port, kind, seq byte, until time.Time) ([]byte, error) {
	if err := p.SetReadTimeout(50 * time.Millisecond); err != nil {
		return nil, err
	}
	var have []byte
	buf := make([]byte, 4096)
	for time.Now().Before(until) {
		n, err := p.Read(buf)
		if err != nil && err != io.EOF {
			return nil, err
		}
		have = append(have, buf[:n]...)
		// Noise can look like the start of a message, so every start is tried.
		for at := range have {
			if m := have[at:]; whole(m) && m[2] == kind && m[3] == seq {
				return m[6 : 6+binary.LittleEndian.Uint16(m[4:])], nil
			}
		}
	}
	return nil, fmt.Errorf("nothing after %d bytes", len(have))
}

// Hello asks the board who it is.
func (b *Board) Hello(ctx context.Context) (Info, error) {
	r, err := b.ask(ctx, hello, nil, 300*time.Millisecond)
	if err != nil {
		return Info{}, err
	}
	if len(r) != 34 || r[0] != version {
		return Info{}, errors.New("the board runs another version")
	}
	name := hex.EncodeToString(r[2:])
	return Info{Name: name, Test: r[1] != 0 || name == testName}, nil
}

// Public asks for the board's public key and checks that it fits the board's name.
func (b *Board) Public(ctx context.Context) (*mlkem.EncapsulationKey768, error) {
	i, err := b.Hello(ctx)
	if err != nil {
		return nil, err
	}
	r, err := b.ask(ctx, public, nil, 300*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if nameOf(r) != i.Name {
		return nil, errors.New("the board's public key doesn't fit its name")
	}
	return mlkem.NewEncapsulationKey768(r)
}

// Open has the board turn a capsule back into its key.
func (b *Board) Open(ctx context.Context, capsule []byte) ([]byte, error) {
	if len(capsule) != mlkem.CiphertextSize768 {
		return nil, errors.New("that capsule has the wrong size")
	}
	return b.ask(ctx, open, capsule, 2*time.Second)
}

// Enroll makes a new key that only this board can give again, and proves it by asking for it once.
func (b *Board) Enroll(ctx context.Context) (capsule, key []byte, err error) {
	i, err := b.Hello(ctx)
	if err != nil {
		return nil, nil, err
	}
	if i.Test {
		return nil, nil, ErrTest
	}
	pub, err := b.Public(ctx)
	if err != nil {
		return nil, nil, err
	}
	key, capsule = pub.Encapsulate()
	back, err := b.Open(ctx, capsule)
	if err != nil {
		return nil, nil, err
	}
	if string(back) != string(key) {
		return nil, nil, errors.New("the board gave back a different key")
	}
	return capsule, key, nil
}
