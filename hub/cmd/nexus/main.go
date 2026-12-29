// Command nexus is the home hub: one program with the feed, the library, the map and the vault.
package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/app"
	"github.com/NandishwarSingh/nexus/hub/internal/board"
	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/library"
	"github.com/NandishwarSingh/nexus/hub/internal/mcpd"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd := "help"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(ctx)
	case "sources":
		err = sources(ctx, os.Args[2:])
	case "grow":
		err = grow(ctx, os.Args[2:])
	case "board":
		err = askBoard(ctx, os.Args[2:])
	default:
		fmt.Fprintln(os.Stderr, "usage: nexus serve | sources FILE | grow DATABASE COUNT | board hello PORT | board name SEED")
		os.Exit(2)
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "nexus:", err)
		os.Exit(1)
	}
}

// askBoard prints the name of the key on a board, or the name a seed's key will have.
func askBoard(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("say hello PORT or name SEED")
	}
	if args[0] == "name" {
		b, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		n, err := board.NameOfSeed(b)
		if err != nil {
			return err
		}
		fmt.Println(n)
		return nil
	}
	i, err := (&board.Board{Port: args[1]}).Hello(ctx)
	if err != nil {
		return err
	}
	fmt.Println(i.Name)
	if i.Test {
		fmt.Fprintln(os.Stderr, "it holds the public test key, or runs the program for test vectors")
	}
	return nil
}

// grow looks things on the map up without waiting for the night. A running hub shows them once it reads the map again.
func grow(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("give it the database and how many things to look up")
	}
	n, err := strconv.Atoi(args[1])
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, args[0])
	if err != nil {
		return err
	}
	defer db.Close()
	g := &graph.Graph{DB: db}
	added, err := g.Grow(ctx, n, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	nodes, links := g.Size()
	fmt.Printf("%d links added, the map has %d things and %d links\n", added, nodes, links)
	return errors.Join(err, db.SetMeta(context.WithoutCancel(ctx), "mentioned", "0"))
}

// sources reads every source in a file once, into a throwaway database, and says which ones answer.
func sources(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("give it the file with the sources")
	}
	dir, err := os.MkdirTemp("", "nexus-sources-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := store.Open(ctx, dir+"/try.db")
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.LoadSeed(ctx, args[0]); err != nil {
		return err
	}
	f := &fetch.Fetcher{DB: db, Log: slog.New(slog.DiscardHandler), Apify: os.Getenv("NEXUS_APIFY")}
	list, err := db.Sources(ctx, `ORDER BY kind, topic`)
	if err != nil {
		return err
	}
	jobs := make(chan int64)
	done := make(chan struct{})
	for range 12 {
		go func() {
			for id := range jobs {
				_ = f.Check(ctx, id)
			}
			done <- struct{}{}
		}()
	}
	for _, s := range list {
		jobs <- s.ID
	}
	close(jobs)
	for range 12 {
		<-done
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	list, err = db.Sources(ctx, `ORDER BY kind, topic`)
	if err != nil {
		return err
	}
	for _, s := range list {
		var n, pics int
		var last int64
		_ = db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(img <> ''), 0), coalesce(max(date), 0) FROM items WHERE source = ?`, s.ID).Scan(&n, &pics, &last)
		fmt.Fprintf(w, "%s\t%s\t%s\t%d items\t%d pictures\t%s\t%s\n", s.Kind, s.Topic, s.Title, n, pics, time.Unix(last, 0).Format(time.DateOnly), s.Error)
	}
	return w.Flush()
}

func env(k, or string) string { return cmp.Or(os.Getenv(k), or) }

// serve runs the hub until it's told to stop. Everything it needs comes from the environment:
//
//	NEXUS_DATA    where everything is kept
//	NEXUS_SEED    the file with topics, sources and the start of the map
//	NEXUS_STUDY   the folder with the posts of study mode, "study" beside the seed unless said
//	NEXUS_LISTEN  address on this machine, 127.0.0.1:8484
//	NEXUS_HOST    the name it's reached by, such as home.tail1234.ts.net
//	NEXUS_OWNER   the tailnet login that may come in
//	NEXUS_DENY    tailnet addresses that may not, separated by commas
//	NEXUS_OPEN    1 turns the door off, only for work on the hub itself
//	NEXUS_GUESTS  address on this machine for visitors, 127.0.0.1:8485. Unset, there are none
//	NEXUS_SHARE   the public address that leads there, such as https://home.tail1234.ts.net:8443
//	NEXUS_BOARD   the serial port of the board that holds the key
//	NEXUS_APIFY   the file with the key for Apify, which reads Reddit
//	NEXUS_COPIES  how many GB of videos and episodes it may keep a copy of, 100. 0 keeps none
//	NEXUS_CLAUDE  path of the claude program, for free questions
//	NEXUS_SIGNIN  the command that signs it in, shown in the app
func serve(ctx context.Context) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	data := env("NEXUS_DATA", "/var/lib/nexus")
	listen := env("NEXUS_LISTEN", "127.0.0.1:8484")
	door := hub.Door{Owner: os.Getenv("NEXUS_OWNER"), Host: os.Getenv("NEXUS_HOST"), Token: rand.Text(), Open: os.Getenv("NEXUS_OPEN") == "1"}
	for _, a := range strings.Split(os.Getenv("NEXUS_DENY"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			door.Deny = append(door.Deny, a)
		}
	}
	if door.Owner == "" && !door.Open {
		return fmt.Errorf("NEXUS_OWNER says who may come in, and it isn't set")
	}
	if door.Open && !strings.HasPrefix(listen, "127.0.0.1:") && !strings.HasPrefix(listen, "localhost:") {
		return fmt.Errorf("NEXUS_OPEN only works on 127.0.0.1")
	}
	for _, d := range []string{"", "pics", "vault", "library", "claude"} {
		if err := os.MkdirAll(filepath.Join(data, d), 0o700); err != nil {
			return err
		}
	}
	db, err := store.Open(ctx, filepath.Join(data, "nexus.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	seed := os.Getenv("NEXUS_SEED")
	if seed != "" {
		if err := db.LoadSeed(ctx, seed); err != nil {
			return err
		}
	}
	v, err := vault.Load(ctx, filepath.Join(data, "vault"))
	if err != nil {
		return err
	}
	lib, err := library.New(db, v, filepath.Join(data, "library"), env("NEXUS_TMP", filepath.Join(os.TempDir(), "nexus")), log)
	if err != nil {
		return err
	}
	g := &graph.Graph{DB: db}
	if err := g.Reload(ctx); err != nil {
		return err
	}
	f := &fetch.Fetcher{DB: db, Log: log, Online: hub.Online, Apify: os.Getenv("NEXUS_APIFY")}
	h := &hub.Hub{DB: db, Vault: v, Lib: lib, Graph: g, Fetch: f, Log: log, Pics: filepath.Join(data, "pics"), Backup: filepath.Join(data, "backup"), SignIn: os.Getenv("NEXUS_SIGNIN")}
	if gb, _ := strconv.Atoi(env("NEXUS_COPIES", "100")); gb > 0 {
		h.Copies, h.CopiesMost = filepath.Join(data, "copies"), int64(gb)*1e9
	}
	if bin := os.Getenv("NEXUS_CLAUDE"); bin != "" {
		limit, _ := strconv.Atoi(env("NEXUS_CLAUDE_CAP", "60"))
		h.Asker = &hub.Claude{Bin: bin, Home: filepath.Join(data, "claude"), MCP: "http://" + listen + "/mcp", Token: door.Token, Cap: limit}
	}
	if h.Study = os.Getenv("NEXUS_STUDY"); h.Study == "" && seed != "" {
		h.Study = filepath.Join(filepath.Dir(seed), "study")
	}
	if p := os.Getenv("NEXUS_BOARD"); p != "" {
		h.Board = &board.Board{Port: p}
		go h.WatchBoard(ctx, 3*time.Second)
	}
	go f.Run(ctx)
	go (&fetch.Pages{Fetcher: f, Dir: h.Pics, SeedDir: filepath.Join(filepath.Dir(seed), "pictures")}).Run(ctx)
	go lib.Run(ctx)
	go h.Run(ctx)
	go h.RunCopies(ctx)
	go h.RunSongs(ctx)
	go h.RunBrain(ctx)
	s := &http.Server{Addr: listen, Handler: h.Handler(door, app.Files(), mcpd.Handler(h, version)), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = s.Shutdown(c)
	}()
	if at := os.Getenv("NEXUS_GUESTS"); at != "" {
		h.Share = os.Getenv("NEXUS_SHARE")
		host := ""
		if u, err := url.Parse(h.Share); err == nil {
			host = u.Hostname()
		}
		if host == "" && !door.Open {
			return fmt.Errorf("NEXUS_SHARE says which address visitors come by, and it isn't set")
		}
		g := &http.Server{Addr: at, Handler: h.Visitors().GuestHandler(host, app.Files(), func() bool { return db.Meta(ctx, "guests") != "off" }), ReadHeaderTimeout: 10 * time.Second, WriteTimeout: time.Minute, IdleTimeout: time.Minute, MaxHeaderBytes: 32 << 10}
		go func() {
			<-ctx.Done()
			c, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_ = g.Shutdown(c)
		}()
		go func() {
			log.Info("visitors may come in", "at", at, "from", h.Share)
			if err := g.ListenAndServe(); err != http.ErrServerClosed {
				log.Error("nobody can visit", "err", err)
			}
		}()
	}
	log.Info("nexus is up", "version", version, "at", listen, "data", data)
	if err := s.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
