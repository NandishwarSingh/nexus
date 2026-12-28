package board

import (
	"bytes"
	"context"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestEnrollAndOpen(t *testing.T) {
	ctx := context.Background()
	f, b := NewFake()
	capsule, key, err := b.Enroll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.Noise = []byte("NXNX\x81half an answer NX")
	f.Drop = 2
	if got, err := b.Open(ctx, capsule); err != nil || !bytes.Equal(got, key) {
		t.Fatalf("over a bad line: %x %v", got, err)
	}
	f.Drop = 3
	if _, err := b.Open(ctx, capsule); !errors.Is(err, ErrSilent) {
		t.Fatalf("a silent board: %v", err)
	}
	f.Pull(true)
	if _, err := b.Open(ctx, capsule); !errors.Is(err, ErrAway) || b.Here() {
		t.Fatalf("a board that's gone: %v", err)
	}
	f.Pull(false)
	if got, err := b.Open(ctx, capsule); err != nil || !bytes.Equal(got, key) {
		t.Fatalf("plugged in again: %v", err)
	}
	_, other := NewFake()
	if got, err := other.Open(ctx, capsule); err != nil || bytes.Equal(got, key) {
		t.Fatalf("another board opened it: %v", err)
	}
}

/* The rest needs the real board, or board/sim, at NEXUS_BOARD_TEST. The program must be the one
 * for test vectors, and NEXUS_VECTORS is the folder with the files from the ACVP server. */

func real(t *testing.T) *Board {
	p := os.Getenv("NEXUS_BOARD_TEST")
	if p == "" {
		t.Skip("no board")
	}
	slow, _ := strconv.Atoi(os.Getenv("NEXUS_BOARD_SLOW"))
	return &Board{Port: p, slow: time.Duration(slow)}
}

type hexed []byte

func (h *hexed) UnmarshalText(b []byte) (err error) { *h, err = hex.DecodeString(string(b)); return }

type group struct {
	ParameterSet, Function string
	Tests                  []struct {
		ID                    int `json:"tcId"`
		D, Z, EK, DK, C, K, M hexed
	}
}

func vectors(t *testing.T, name string) []group {
	dir := os.Getenv("NEXUS_VECTORS")
	if dir == "" {
		t.Skip("no vectors")
	}
	var out [2]struct{ TestGroups []group }
	for k, f := range []string{"prompt", "expectedResults"} {
		b, err := os.ReadFile(filepath.Join(dir, name+"-"+f+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &out[k]); err != nil {
			t.Fatal(err)
		}
	}
	for g := range out[0].TestGroups {
		for k := range out[0].TestGroups[g].Tests {
			q, a := &out[0].TestGroups[g].Tests[k], out[1].TestGroups[g].Tests[k]
			if q.ID != a.ID {
				t.Fatal("the two files don't belong together")
			}
			if q.EK == nil {
				q.EK = a.EK
			}
			if q.DK == nil {
				q.DK = a.DK
			}
			q.K = a.K
		}
	}
	return out[0].TestGroups
}

func TestRealVectors(t *testing.T) {
	b, ctx, n := real(t), context.Background(), 0
	for _, g := range vectors(t, "ML-KEM-keyGen-FIPS203") {
		if g.ParameterSet != "ML-KEM-768" {
			continue
		}
		for _, c := range g.Tests {
			got, err := b.ask(ctx, keys, slices.Concat(c.D, c.Z), 20*time.Second)
			if err != nil || !bytes.Equal(got, slices.Concat(c.EK, c.DK)) {
				t.Errorf("key %d: %v", c.ID, err)
			}
			n++
		}
	}
	for _, g := range vectors(t, "ML-KEM-encapDecap-FIPS203") {
		if g.ParameterSet != "ML-KEM-768" || g.Function != "decapsulation" {
			continue
		}
		for _, c := range g.Tests {
			got, err := b.ask(ctx, openWith, slices.Concat(c.DK, c.C), 20*time.Second)
			if err != nil || !bytes.Equal(got, c.K) {
				t.Errorf("opening %d: %v", c.ID, err)
			}
			n++
		}
	}
	t.Logf("%d vectors", n)
}

func count(t *testing.T, or int) int {
	if testing.Short() {
		return or / 20
	}
	return or
}

func TestRealOpens(t *testing.T) {
	b, ctx := real(t), context.Background()
	pub, err := b.Public(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var took []time.Duration
	n := count(t, 100)
	for k := range n {
		key, capsule := pub.Encapsulate()
		at := time.Now()
		got, err := b.Open(ctx, capsule)
		took = append(took, time.Since(at))
		if err != nil || !bytes.Equal(got, key) {
			t.Fatalf("opening %d: %v", k, err)
		}
		capsule[k*7%len(capsule)] ^= 1
		if got, err := b.Open(ctx, capsule); err != nil || bytes.Equal(got, key) {
			t.Fatalf("a changed capsule %d gave the key: %v", k, err)
		}
	}
	slices.Sort(took)
	t.Logf("%d opened, %d changed ones refused, median %v, slowest %v", n, n, took[n/2], took[n-1])
}

// A capsule made for another board's key must not open, and must not look like an error either.
func TestRealOtherKey(t *testing.T) {
	b, ctx := real(t), context.Background()
	n := count(t, 100)
	for k := range n {
		dk, err := mlkem.GenerateKey768()
		if err != nil {
			t.Fatal(err)
		}
		key, capsule := dk.EncapsulationKey().Encapsulate()
		if got, err := b.Open(ctx, capsule); err != nil || bytes.Equal(got, key) {
			t.Fatalf("a capsule for another key, %d: %v", k, err)
		}
	}
	t.Logf("%d capsules for other keys gave nothing", n)
}

// TestRealPull wants NEXUS_BOARD_USB, the board's place on the USB bus, and root. It cuts the
// connection while the board is working on an answer.
func TestRealPull(t *testing.T) {
	b, ctx, usb := real(t), context.Background(), os.Getenv("NEXUS_BOARD_USB")
	if usb == "" {
		t.Skip("no USB place")
	}
	pub, err := b.Public(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const n = 10
	for k := range n {
		key, capsule := pub.Encapsulate()
		done := make(chan error, 1)
		go func() { _, err := b.Open(ctx, capsule); done <- err }()
		time.Sleep(time.Duration(5+k*12) * time.Millisecond)
		if err := os.WriteFile("/sys/bus/usb/drivers/usb/unbind", []byte(usb), 0); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err == nil {
			t.Errorf("pull %d came too late to be in the middle", k)
		}
		if b.Here() {
			t.Errorf("pull %d: it still looks plugged in", k)
		}
		if err := os.WriteFile("/sys/bus/usb/drivers/usb/bind", []byte(usb), 0); err != nil {
			t.Fatal(err)
		}
		for until := time.Now().Add(8 * time.Second); !b.Here() && time.Now().Before(until); {
			time.Sleep(50 * time.Millisecond)
		}
		if got, err := b.Open(ctx, capsule); err != nil || !bytes.Equal(got, key) {
			t.Fatalf("after pull %d: %v", k, err)
		}
	}
	t.Logf("pulled %d times in the middle of an answer, and it worked again each time", n)
}

func TestRealBrokenMessages(t *testing.T) {
	b, ctx := real(t), context.Background()
	want, err := b.Hello(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.connect()
	if err != nil {
		t.Fatal(err)
	}
	n := count(t, 10000)
	pick := make([]byte, 4)
	for k := range n {
		rand.Read(pick)
		body := make([]byte, int(pick[0])%64)
		rand.Read(body)
		f := frame(pick[1]%6, pick[2], body)
		switch k % 5 {
		case 0: // a wrong length
			f[4], f[5] = pick[2], pick[3]
		case 1: // cut short
			f = f[:int(pick[2])%len(f)]
		case 2: // one wrong bit
			f[int(pick[2])%len(f)] ^= 1 << (pick[3] % 8)
		case 3: // only noise
			rand.Read(f)
		}
		if _, err := p.Write(f); err != nil {
			t.Fatal(err)
		}
		if k%100 == 99 {
			p.Close()
			time.Sleep(30 * time.Millisecond * max(b.slow, 1))
			if got, err := b.Hello(ctx); err != nil || got != want {
				t.Fatalf("after %d broken messages: %v %v", k+1, got, err)
			}
			if p, err = b.connect(); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.Close()
	t.Logf("%d broken messages", n)
}
