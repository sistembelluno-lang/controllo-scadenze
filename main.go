// CONTROLLO_SISTEM - Gestione Scadenze Ufficio
// Programma portabile: un unico .exe che avvia un piccolo server locale
// (solo 127.0.0.1) e apre l'interfaccia in una finestra dedicata.
// I dati vengono salvati in "scadenze_dati.json" accanto all'eseguibile.
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web/index.html
var indexHTML []byte

const (
	appName    = "ControlloScadenze"
	appVersion = "1.0.0"
	port       = 47811
	dataFile   = "scadenze_dati.json"
	backupDir  = "backup"
	maxBackups = 60
)

var (
	dataDir  string
	mu       sync.Mutex
	lastPing atomic.Int64
	byeAt    atomic.Int64
)

func main() {
	avvio := false
	noBrowser := false
	for _, a := range os.Args[1:] {
		switch strings.ToLower(a) {
		case "--avvio", "/avvio":
			avvio = true
		case "--no-browser":
			noBrowser = true
		}
	}

	dataDir = resolveDataDir()
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		// Il programma è già in esecuzione: riapro soltanto la finestra.
		if !avvio && !noBrowser {
			openUI(url)
		}
		return
	}

	// Avvio automatico con Windows: apro la finestra solo se c'è qualcosa da segnalare.
	if avvio && !needsAttention() {
		ln.Close()
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/api/data", handleData)
	mux.HandleFunc("/api/info", handleInfo)
	mux.HandleFunc("/api/autostart", handleAutostart)
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Unix())
		byeAt.Store(0)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/bye", func(w http.ResponseWriter, r *http.Request) {
		byeAt.Store(time.Now().Unix())
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		go func() { time.Sleep(300 * time.Millisecond); os.Exit(0) }()
	})
	mux.HandleFunc("/api/apricartella", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
			return
		}
		openFolder(dataDir)
		w.WriteHeader(http.StatusNoContent)
	})

	lastPing.Store(time.Now().Unix())
	if !noBrowser {
		go watchdog()
		go func() { time.Sleep(250 * time.Millisecond); openUI(url) }()
	}

	srv := &http.Server{Handler: guard(mux), ReadHeaderTimeout: 10 * time.Second}
	_ = srv.Serve(ln)
}

// guard accetta solo richieste dirette a localhost (protezione da DNS rebinding).
func guard(next http.Handler) http.Handler {
	ok := map[string]bool{
		fmt.Sprintf("127.0.0.1:%d", port): true,
		fmt.Sprintf("localhost:%d", port):  true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok[strings.ToLower(r.Host)] {
			http.Error(w, "accesso negato", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			if o := r.Header.Get("Origin"); o != "" && o != "null" {
				if !ok[strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(o), "http://"), "https://")] {
					http.Error(w, "origine non consentita", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// watchdog chiude il programma quando la finestra viene chiusa.
func watchdog() {
	for {
		time.Sleep(3 * time.Second)
		now := time.Now().Unix()
		if b := byeAt.Load(); b != 0 && now-b > 12 {
			os.Exit(0)
		}
		if now-lastPing.Load() > 600 {
			os.Exit(0)
		}
	}
}

func resolveDataDir() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if writable(dir) {
			return dir
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	dir := filepath.Join(base, appName)
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(indexHTML)
}

func handleData(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(dataDir, dataFile)
	switch r.Method {
	case http.MethodGet:
		mu.Lock()
		b, err := os.ReadFile(path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if os.IsNotExist(err) {
			w.Write([]byte("null"))
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Write(b)
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, 50<<20))
		if err != nil || !json.Valid(body) {
			http.Error(w, "dati non validi", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if err := makeDailyBackup(path); err != nil {
			// il backup non deve bloccare il salvataggio
			fmt.Fprintln(os.Stderr, "backup:", err)
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, body, 0o644); err != nil {
			http.Error(w, "impossibile salvare: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.Rename(tmp, path); err != nil {
			http.Error(w, "impossibile salvare: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
	}
}

// makeDailyBackup conserva una copia dei dati per ogni giorno (ultimi maxBackups).
func makeDailyBackup(path string) error {
	cur, err := os.ReadFile(path)
	if err != nil {
		return nil // niente da salvare
	}
	dir := filepath.Join(dataDir, backupDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := filepath.Join(dir, "scadenze_"+time.Now().Format("2006-01-02")+".json")
	if _, err := os.Stat(name); err == nil {
		return nil
	}
	if err := os.WriteFile(name, cur, 0o644); err != nil {
		return err
	}
	entries, _ := filepath.Glob(filepath.Join(dir, "scadenze_*.json"))
	sort.Strings(entries)
	for len(entries) > maxBackups {
		os.Remove(entries[0])
		entries = entries[1:]
	}
	return nil
}

func handleInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"version":   appVersion,
		"dataPath":  filepath.Join(dataDir, dataFile),
		"backupDir": filepath.Join(dataDir, backupDir),
		"autostart": autostartEnabled(),
		"windows":   isWindows,
	})
}

func handleAutostart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "richiesta non valida", http.StatusBadRequest)
		return
	}
	if err := setAutostart(req.On); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"autostart": autostartEnabled()})
}

// needsAttention verifica se esistono scadenze scadute o in preavviso.
func needsAttention() bool {
	b, err := os.ReadFile(filepath.Join(dataDir, dataFile))
	if err != nil {
		return true // primo avvio: mostro il programma
	}
	var db struct {
		Settings struct {
			PreavvisoDefault int `json:"preavvisoDefault"`
		} `json:"settings"`
		Elementi []struct {
			ID     string `json:"id"`
			Attivo *bool  `json:"attivo"`
		} `json:"elementi"`
		Scadenze []struct {
			ElementoID string `json:"elementoId"`
			Data       string `json:"data"`
			Preavviso  *int   `json:"preavviso"`
			Stato      string `json:"stato"`
		} `json:"scadenze"`
	}
	if err := json.Unmarshal(b, &db); err != nil {
		return true
	}
	inactive := map[string]bool{}
	for _, e := range db.Elementi {
		if e.Attivo != nil && !*e.Attivo {
			inactive[e.ID] = true
		}
	}
	def := db.Settings.PreavvisoDefault
	if def <= 0 {
		def = 30
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	for _, s := range db.Scadenze {
		if s.Stato == "completata" || inactive[s.ElementoID] {
			continue
		}
		d, err := time.ParseInLocation("2006-01-02", s.Data, time.Local)
		if err != nil {
			continue
		}
		p := def
		if s.Preavviso != nil {
			p = *s.Preavviso
		}
		days := int(d.Sub(today).Hours() / 24)
		if days <= p {
			return true
		}
	}
	return false
}
