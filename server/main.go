// Drąsiai server: an online Truth or Dare game. One small program that serves the game page
// and runs the rooms. Run it on any computer; friends open its address in a browser or the app.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

var version = "1.0.0"

var (
	errTooFast = errors.New("too fast, slow down")
	errGone    = errors.New("you are not in this room any more")
)

func main() {
	port := flag.Int("port", 8700, "port to listen on")
	addr := flag.String("addr", "", "address to listen on (empty = all)")
	autostart := flag.Bool("autostart", false, "Windows: start this server when you sign in")
	noAutostart := flag.Bool("no-autostart", false, "Windows: stop starting this server when you sign in")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *showVersion {
		fmt.Println("Drasiai server", version)
		return
	}
	logDir := os.TempDir()
	if d, err := os.UserCacheDir(); err == nil {
		logDir = filepath.Join(d, "Drasiai")
	}
	_ = os.MkdirAll(logDir, 0o755)
	if f, err := os.OpenFile(filepath.Join(logDir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if st, _ := f.Stat(); st != nil && st.Size() > 5<<20 {
			_ = f.Truncate(0)
		}
		log.SetOutput(io.MultiWriter(os.Stderr, f))
	}
	if runtime.GOOS == "windows" && (*autostart || *noAutostart) {
		exe, _ := os.Executable()
		key := `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
		var cmd *exec.Cmd
		if *autostart {
			cmd = exec.Command("reg", "add", key, "/v", "DrasiaiServer", "/t", "REG_SZ", "/d", fmt.Sprintf(`"%s" -port %d`, exe, *port), "/f")
		} else {
			cmd = exec.Command("reg", "delete", key, "/v", "DrasiaiServer", "/f")
		}
		out, err := cmd.CombinedOutput()
		log.Printf("autostart: %s %v", out, err)
		if *noAutostart {
			return
		}
	}
	s := NewServer()
	go s.cleanLoop()
	srv := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", *addr, *port),
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("Drasiai server %s on http://localhost:%d", version, *port)
	log.Fatal(srv.ListenAndServe())
}
