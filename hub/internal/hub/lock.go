package hub

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/board"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

// Lock is the vault's state together with whether the board is plugged in right now.
type Lock struct {
	vault.State
	Here bool `json:"here"`
}

func (h *Hub) Lock() Lock { return Lock{h.Vault.State(), h.Board.Here()} }

// WatchBoard makes the board the everyday key. Pulling it locks everything within a few
// seconds, whoever opened it. Plugging it in, or starting with it in, opens everything.
// Locking by hand stays locked until someone opens it by hand or puts the board in again.
func (h *Hub) WatchBoard(ctx context.Context, every time.Duration) {
	if h.Board == nil {
		return
	}
	before, tries := false, 0
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		here, s := h.Board.Here(), h.Vault.State()
		switch {
		case before && !here && s.Board:
			if err := h.lockUp(); err != nil {
				h.Log.Error("the board is gone, and locking failed", "err", err)
			} else {
				h.Log.Info("the board is gone, locked")
			}
			before = false
		case !before && here && s.Board && !s.Open:
			// The board needs a moment after it gets power, so it's asked a few times.
			err := h.openWithBoard(ctx)
			if err == nil {
				h.Log.Info("opened with the board")
			} else if tries++; tries < 10 {
				break
			} else {
				h.Log.Warn("the board is here but didn't open it", "err", err)
			}
			before, tries = true, 0
		default:
			before, tries = here, 0
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (h *Hub) lockUp() error {
	if err := h.Vault.Lock(); err != nil {
		return err
	}
	// What was shown followed the owner's taste, so it goes too.
	h.mu.Lock()
	h.lines, h.order = nil, nil
	h.mu.Unlock()
	return nil
}

func (h *Hub) openWithBoard(ctx context.Context) error {
	err := h.Vault.UnlockBoard(ctx, func(capsule []byte) ([]byte, error) { return h.Board.Open(ctx, capsule) })
	if errors.Is(err, vault.ErrWrong) {
		return board.ErrOther
	}
	return err
}

func (h *Hub) boardRoutes(on route2) {
	on("POST /api/vault/board", func(w http.ResponseWriter, r *http.Request) error {
		s := h.Vault.State()
		if !s.Open {
			return vault.ErrLocked
		}
		if !s.Password {
			return bad("Choose your master password first. It's the way back in if the board breaks.")
		}
		if h.Board == nil {
			return board.ErrAway
		}
		capsule, key, err := h.Board.Enroll(r.Context())
		if err != nil {
			return err
		}
		if err := h.Vault.AddBoard(capsule, key); err != nil {
			return err
		}
		h.DB.Note(r.Context(), "lock", "The board opens your things now")
		return reply(w, h.Lock())
	})
	on("DELETE /api/vault/board", func(w http.ResponseWriter, r *http.Request) error {
		if err := h.Vault.DropBoard(); err != nil {
			return err
		}
		return reply(w, h.Lock())
	})
	on("POST /api/vault/board/open", func(w http.ResponseWriter, r *http.Request) error {
		if h.Board == nil {
			return board.ErrAway
		}
		if err := h.openWithBoard(context.WithoutCancel(r.Context())); err != nil {
			return err
		}
		return reply(w, h.Lock())
	})
}
