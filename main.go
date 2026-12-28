// Tekniq Pro runs a PS4 gaming shop: it meters play per game, wakes and rests the consoles over
// the local network, and serves its panel to this device and to phones on the same Wi-Fi.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"psshop/internal/lan"
	"psshop/internal/ps4"
	"psshop/internal/secret"
	"psshop/internal/shop"
	"psshop/internal/sim"
	"psshop/internal/store"
	"psshop/internal/web"
	ui "psshop/web"
)

var version = "dev"

const findPort = 8788

func main() {
	port := flag.Int("port", 8787, "port of the panel")
	data := flag.String("data", "", "data folder")
	demo := flag.Bool("demo", false, "make-believe consoles, separate data")
	background := flag.Bool("background", false, "do not open the panel")
	platform := flag.String("platform", runtime.GOOS, "")
	netinfo := flag.String("netinfo", "", "file listing local addresses and DNS (Android)")
	tz := flag.String("tz", "", "time zone as name,offset-seconds (Android)")
	show := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *show {
		fmt.Println(version)
		return
	}
	lan.File = *netinfo
	setZone(*tz)
	if *netinfo != "" {
		net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			server := lan.DNS()
			if server == "" {
				server = "8.8.8.8"
			}
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(server, "53"))
		}}
	}
	if *demo && *port == 8787 {
		*port = 8790
	}
	if *data == "" {
		*data = defaultData()
	}
	if *demo {
		*data = filepath.Join(*data, "demo")
	}
	if err := run(*port, *data, *demo, *background, *platform); err != nil {
		log.Println(err)
		alert(err.Error())
		os.Exit(1)
	}
}

func defaultData() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "TekniqPro")
}

// setZone exists because Go cannot read the zone of an Android phone.
func setZone(tz string) {
	name, offset, ok := strings.Cut(tz, ",")
	if !ok {
		return
	}
	if loc, err := time.LoadLocation(name); err == nil {
		time.Local = loc
		return
	}
	var seconds int
	if _, err := fmt.Sscan(offset, &seconds); err == nil {
		time.Local = time.FixedZone(name, seconds)
	}
}

func run(port int, data string, demo, background bool, platform string) error {
	address := fmt.Sprintf("http://localhost:%d", port)
	// A second start just opens the panel of the first.
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		if alreadyRunning(address) {
			if !background {
				openPanel(address)
			}
			return nil
		}
		return fmt.Errorf("المنفذ %d مستخدم من برنامج آخر", port)
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return fmt.Errorf("تعذر إنشاء مجلد البيانات: %w", err)
	}
	logTo(filepath.Join(data, "tekniq-pro.log"))
	log.Printf("Tekniq Pro %s starting on %s, data in %s", version, platform, data)
	db, err := store.Open(filepath.Join(data, "shop.db"))
	if err != nil {
		return fmt.Errorf("تعذر فتح ملف البيانات: %w", err)
	}
	box, err := secret.Load(filepath.Join(data, "secret.key"))
	if err != nil {
		return fmt.Errorf("تعذر فتح مفتاح التشفير: %w", err)
	}
	web.DropForeignKeys(db, box)

	now := func() int64 { return time.Now().UnixMilli() }
	drivers := map[string]shop.Driver{"PS4": ps4.Driver{Client: ps4.NewClient()}}
	var pretend *sim.Driver
	if demo {
		pretend = sim.New()
		drivers["PS4"] = pretend
		if err := seedDemo(db, pretend, box, now()); err != nil {
			return err
		}
	}
	s := shop.New(db, now)
	runner := shop.NewRunner(s, drivers, box)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	opts := web.Options{Shop: s, Runner: runner, Box: box, DataDir: data, Now: now, Port: port, UI: ui.FS(),
		Version: version, Platform: platform, Demo: pretend}
	if platform != "android" {
		opts.Quit = stop
	}
	if !demo {
		opts.AutostartGet, opts.AutostartSet = autostart()
	}
	app := web.New(opts)
	srv := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			log.Println("server:", err)
			stop()
		}
	}()
	go runner.Run(ctx)
	go answerPhones(ctx, port, s)
	go func() {
		for {
			app.AutoBackup()
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	}()
	if !background {
		openPanel(address)
	}
	if platform == "android" {
		// The app holds the other end of this pipe. When the app goes, so does the service.
		go func() { io.Copy(io.Discard, os.Stdin); stop() }()
	}
	waitForSignal(ctx, stop)

	end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	srv.Shutdown(end)
	return s.Swap(func(old *store.Store) (*store.Store, error) { return nil, old.Close() })
}

func alreadyRunning(address string) bool {
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(address + "/api/boot")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return strings.Contains(string(b), `"shopName"`)
}

// answerPhones lets the phone app find this device without typing an address.
func answerPhones(ctx context.Context, port int, s *shop.Shop) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: findPort})
	if err != nil {
		return
	}
	go func() { <-ctx.Done(); conn.Close() }()
	buf := make([]byte, 64)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			time.Sleep(time.Second)
			continue
		}
		if string(buf[:n]) != "PSSHOP?" {
			continue
		}
		name := ""
		s.Read(func(db *store.Store) { name = db.Setting("shop_name") })
		conn.WriteToUDP([]byte(fmt.Sprintf("PSSHOP %d %s", port, name)), from)
	}
}

// logTo keeps one log file of at most a few megabytes.
func logTo(path string) {
	if st, err := os.Stat(path); err == nil && st.Size() > 2<<20 {
		os.Rename(path, path+".old")
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		log.SetOutput(io.MultiWriter(f, os.Stderr))
		if runtime.GOOS == "windows" {
			log.SetOutput(f)
		}
	}
}
