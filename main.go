// CONTROLLO_SISTEM - Gestione Scadenze Ufficio
//
// Programma portabile: un unico .exe che avvia un piccolo server locale
// (solo 127.0.0.1) e apre l'interfaccia in una finestra dedicata.
//
// MULTI-PC: i dati stanno in una cartella (anche condivisa in rete, es.
// \\SERVER\Scadenze\dati). Ogni PC esegue il proprio .exe; le modifiche vengono
// inviate come singole operazioni (aggiungi/modifica/elimina un record) e
// applicate sul file comune sotto un file di blocco, così più utenti possono
// lavorare insieme senza sovrascriversi.
package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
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
	appVersion = "1.2.0"
	basePort   = 47811
	dataFile   = "scadenze_dati.json"
	lockFile   = "scadenze_dati.lock"
	iniFile    = "ControlloScadenze.ini"
	backupDir  = "backup"
	presDir    = "utenti_collegati"
	maxBackups = 60
)

var (
	port     int
	exeDir   string
	userName string
	hostName string

	dirMu   sync.RWMutex
	dataDir string

	mu       sync.Mutex // serializza le scritture di questo PC
	lastPing atomic.Int64
	byeAt    atomic.Int64
	uiSeen   atomic.Bool // la pagina è stata caricata da un browser
	fallback bool        // la cartella dati prevista non era scrivibile

	logMu   sync.Mutex
	logPath string
)

// logf scrive un registro locale (%LOCALAPPDATA%\ControlloScadenze\ControlloScadenze.log)
func logf(format string, a ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	if logPath == "" {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s  %s\r\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

func initLog() {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, appName)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	logPath = filepath.Join(dir, appName+".log")
	if st, err := os.Stat(logPath); err == nil && st.Size() > 1<<20 {
		os.Remove(logPath)
	}
}

// showUI apre la finestra e controlla che si sia davvero aperta; altrimenti prova il
// browser predefinito e, come ultima possibilità, mostra un messaggio con l'indirizzo.
func showUI(url string) {
	uiSeen.Store(false)
	wait := func(d time.Duration) bool {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			if uiSeen.Load() {
				return true
			}
			time.Sleep(200 * time.Millisecond)
		}
		return uiSeen.Load()
	}
	if err := openAppWindow(url); err != nil {
		logf("finestra Edge/Chrome non avviata: %v", err)
	} else if wait(15 * time.Second) {
		logf("finestra aperta")
		return
	} else {
		logf("finestra Edge/Chrome avviata ma la pagina non si è caricata")
	}
	if err := openDefaultBrowser(url); err != nil {
		logf("browser predefinito non avviato: %v", err)
	} else if wait(20 * time.Second) {
		logf("pagina aperta nel browser predefinito")
		return
	}
	logf("nessuna finestra aperta: mostro il messaggio")
	msgBox("Controllo Scadenze",
		"Il programma è avviato ma non riesce ad aprire la finestra.\n\n"+
			"Apri Microsoft Edge o Google Chrome e scrivi nella barra degli indirizzi:\n\n    "+url+
			"\n\nRegistro degli errori:\n"+logPath, true)
}

func getDataDir() string  { dirMu.RLock(); defer dirMu.RUnlock(); return dataDir }
func setDataDir(d string) { dirMu.Lock(); dataDir = d; dirMu.Unlock() }

func main() {
	initLog()
	defer func() {
		if r := recover(); r != nil {
			logf("ERRORE GRAVE: %v", r)
			msgBox("Controllo Scadenze", fmt.Sprintf("Errore imprevisto:\n%v\n\nRegistro: %s", r, logPath), true)
		}
	}()
	avvio, noBrowser := false, false
	for _, a := range os.Args[1:] {
		switch strings.ToLower(a) {
		case "--avvio", "/avvio":
			avvio = true
		case "--no-browser":
			noBrowser = true
		}
	}

	userName = os.Getenv("USERNAME")
	if userName == "" {
		userName = os.Getenv("USER")
	}
	if userName == "" {
		userName = "utente"
	}
	hostName, _ = os.Hostname()
	if hostName == "" {
		hostName = "PC"
	}
	// porta diversa per ogni utente (utile su server terminal / desktop remoto)
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(userName)))
	port = basePort + int(h.Sum32()%400)

	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	} else {
		exeDir = "."
	}
	setDataDir(resolveDataDir())

	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	logf("avvio v%s  exe=%s  utente=%s@%s  dati=%s  args=%v", appVersion, exeDir, userName, hostName, getDataDir(), os.Args[1:])
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		if avvio || noBrowser {
			return
		}
		// già in esecuzione per questo utente: chiedo all'istanza attiva di mostrare la finestra
		cl := http.Client{Timeout: 4 * time.Second}
		resp, e := cl.Post(url+"api/show", "text/plain", nil)
		if e == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				logf("istanza già attiva: richiesta apertura finestra")
				return
			}
			// versione precedente rimasta aperta in background: la chiudo
			logf("istanza di una versione precedente (%d): la chiudo", resp.StatusCode)
			if r2, e2 := cl.Post(url+"api/quit", "text/plain", nil); e2 == nil {
				r2.Body.Close()
			}
			for i := 0; i < 20 && err != nil; i++ {
				time.Sleep(250 * time.Millisecond)
				ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			}
		}
		if err != nil {
			logf("porta %d occupata: %v", port, err)
			msgBox("Controllo Scadenze", fmt.Sprintf(
				"Impossibile avviare il programma: la porta %d è occupata da un altro programma.\n\n"+
					"Prova a riavviare il PC. Se il problema rimane, contatta l'assistenza.\n\nRegistro: %s", port, logPath), true)
			return
		}
	}
	if avvio && !needsAttention() {
		ln.Close()
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/api/data", handleData)
	mux.HandleFunc("/api/ops", handleOps)
	mux.HandleFunc("/api/info", handleInfo)
	mux.HandleFunc("/api/datadir", handleDataDir)
	mux.HandleFunc("/api/autostart", handleAutostart)
	mux.HandleFunc("/api/collegamento", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
			return
		}
		p, err := createDesktopShortcut()
		if err != nil {
			logf("collegamento non creato: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		logf("collegamento creato: %s", p)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"path": p})
	})
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		if !noBrowser {
			go showUI(url)
		}
	})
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
		go func() { time.Sleep(300 * time.Millisecond); exit() }()
	})
	mux.HandleFunc("/api/apricartella", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Query().Get("exe") == "1" {
			openFolder(exeDir)
		} else {
			openFolder(getDataDir())
		}
		w.WriteHeader(http.StatusNoContent)
	})

	lastPing.Store(time.Now().Unix())
	go presence()
	if !noBrowser {
		go watchdog()
		go func() { time.Sleep(250 * time.Millisecond); showUI(url) }()
	}
	srv := &http.Server{Handler: guard(mux), ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(ln); err != nil {
		logf("server terminato: %v", err)
	}
}

func exit() {
	logf("chiusura")
	os.Remove(presenceFile(getDataDir()))
	os.Exit(0)
}

// guard accetta solo richieste dirette a localhost (protezione da DNS rebinding).
func guard(next http.Handler) http.Handler {
	ok := map[string]bool{
		fmt.Sprintf("127.0.0.1:%d", port): true,
		fmt.Sprintf("localhost:%d", port): true,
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
			exit()
		}
		if now-lastPing.Load() > 600 {
			exit()
		}
	}
}

/* ------------------------------------------------------------------ */
/* cartella dati                                                        */
/* ------------------------------------------------------------------ */

func userIniPath() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, appName, iniFile)
}

// readIni legge "cartella_dati=..." da un file .ini.
func readIni(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "cartella_dati") {
			v = strings.Trim(strings.TrimSpace(v), `"`)
			if v != "" && !filepath.IsAbs(v) && !strings.HasPrefix(v, `\\`) {
				v = filepath.Join(exeDir, v)
			}
			return v
		}
	}
	return ""
}

// resolveDataDir: 1) .ini dell'utente  2) .ini accanto all'exe  3) cartella "dati" accanto all'exe
// 4) se non scrivibile, %APPDATA%\ControlloScadenze
func resolveDataDir() string {
	for _, ini := range []string{userIniPath(), filepath.Join(exeDir, iniFile)} {
		if ini == "" {
			continue
		}
		if d := readIni(ini); d != "" {
			return d
		}
	}
	def := filepath.Join(exeDir, "dati")
	// compatibilità con la versione 1.0 (dati accanto all'exe)
	old := filepath.Join(exeDir, dataFile)
	if _, err := os.Stat(old); err == nil {
		if _, err := os.Stat(filepath.Join(def, dataFile)); os.IsNotExist(err) {
			if os.MkdirAll(def, 0o755) == nil {
				os.Rename(old, filepath.Join(def, dataFile))
			}
		}
	}
	if os.MkdirAll(def, 0o755) == nil && writable(def) {
		return def
	}
	fallback = true
	logf("cartella %s non scrivibile: uso la cartella locale", def)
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

/* ------------------------------------------------------------------ */
/* utenti collegati                                                     */
/* ------------------------------------------------------------------ */

func presenceFile(dir string) string {
	return filepath.Join(dir, presDir, safeName(userName+"@"+hostName)+".txt")
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
}

func presence() {
	for {
		dir := getDataDir()
		_ = os.MkdirAll(filepath.Join(dir, presDir), 0o755)
		_ = os.WriteFile(presenceFile(dir), []byte(userName+"@"+hostName+"\n"+time.Now().Format(time.RFC3339)), 0o644)
		time.Sleep(30 * time.Second)
	}
}

func onlineUsers() []string {
	files, _ := filepath.Glob(filepath.Join(getDataDir(), presDir, "*.txt"))
	out := []string{}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		if time.Since(st.ModTime()) < 100*time.Second {
			out = append(out, strings.TrimSuffix(filepath.Base(f), ".txt"))
		} else if time.Since(st.ModTime()) > 24*time.Hour {
			os.Remove(f)
		}
	}
	sort.Strings(out)
	return out
}

/* ------------------------------------------------------------------ */
/* database e blocco                                                    */
/* ------------------------------------------------------------------ */

type Rec = map[string]any

type DB struct {
	Version   int            `json:"version"`
	Rev       int64          `json:"rev"`
	Settings  map[string]any `json:"settings"`
	Categorie []Rec          `json:"categorie"`
	Elementi  []Rec          `json:"elementi"`
	Scadenze  []Rec          `json:"scadenze"`
	SalvatoIl string         `json:"salvatoIl,omitempty"`
	SalvatoDa string         `json:"salvatoDa,omitempty"`
}

var errBusy = errors.New("il file dati è occupato da un altro PC, riprova tra qualche secondo")

// withLock crea un file di blocco esclusivo nella cartella dati (funziona anche su condivisioni di rete).
func withLock(dir string, fn func() error) error {
	lp := filepath.Join(dir, lockFile)
	deadline := time.Now().Add(15 * time.Second)
	for {
		f, err := os.OpenFile(lp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%s@%s %s", userName, hostName, time.Now().Format(time.RFC3339))
			f.Close()
			defer os.Remove(lp)
			return fn()
		}
		if st, e := os.Stat(lp); e == nil && time.Since(st.ModTime()) > 30*time.Second {
			os.Remove(lp) // blocco orfano (PC spento durante un salvataggio)
			continue
		}
		if time.Now().After(deadline) {
			return errBusy
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func readDB(dir string) (*DB, []byte, error) {
	var b []byte
	var err error
	for i := 0; i < 3; i++ { // piccola ripetizione in caso di lettura durante una scrittura
		b, err = os.ReadFile(filepath.Join(dir, dataFile))
		if err != nil {
			return nil, nil, err
		}
		var db DB
		if err = json.Unmarshal(b, &db); err == nil {
			return &db, b, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, nil, err
}

func writeDB(dir string, db *DB) ([]byte, error) {
	if err := makeDailyBackup(dir); err != nil {
		fmt.Fprintln(os.Stderr, "backup:", err)
	}
	b, err := json.MarshalIndent(db, "", " ")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, dataFile)
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%s.tmp", dataFile, safeName(hostName)))
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		// alcune condivisioni non permettono di rinominare sopra un file esistente
		if err2 := os.WriteFile(path, b, 0o644); err2 != nil {
			os.Remove(tmp)
			return nil, err
		}
		os.Remove(tmp)
	}
	return b, nil
}

func makeDailyBackup(dir string) error {
	cur, err := os.ReadFile(filepath.Join(dir, dataFile))
	if err != nil {
		return nil
	}
	bdir := filepath.Join(dir, backupDir)
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		return err
	}
	name := filepath.Join(bdir, "scadenze_"+time.Now().Format("2006-01-02")+".json")
	if _, err := os.Stat(name); err == nil {
		return nil
	}
	if err := os.WriteFile(name, cur, 0o644); err != nil {
		return err
	}
	entries, _ := filepath.Glob(filepath.Join(bdir, "scadenze_*.json"))
	sort.Strings(entries)
	for len(entries) > maxBackups {
		os.Remove(entries[0])
		entries = entries[1:]
	}
	return nil
}

/* ------------------------------------------------------------------ */
/* HTTP                                                                 */
/* ------------------------------------------------------------------ */

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	uiSeen.Store(true)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(indexHTML)
}

// GET /api/data[?rev=N] : restituisce i dati (204 se la revisione non è cambiata)
func handleData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
		return
	}
	db, b, err := readDB(getDataDir())
	w.Header().Set("Cache-Control", "no-store")
	if os.IsNotExist(err) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("null"))
		return
	}
	if err != nil {
		http.Error(w, "impossibile leggere i dati: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if q := r.URL.Query().Get("rev"); q != "" && q == fmt.Sprint(db.Rev) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

type Op struct {
	Op   string          `json:"op"`   // put | del | settings | replace
	Coll string          `json:"coll"` // categorie | elementi | scadenze
	ID   string          `json:"id"`
	Rec  Rec             `json:"rec"`
	DB   json.RawMessage `json:"db"`
}

// POST /api/ops : applica le modifiche al file comune e restituisce i dati aggiornati
func handleOps(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Ops []Op `json:"ops"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 50<<20)).Decode(&req); err != nil {
		http.Error(w, "richiesta non valida", http.StatusBadRequest)
		return
	}
	dir := getDataDir()
	var out []byte
	mu.Lock()
	err := withLock(dir, func() error {
		db, _, err := readDB(dir)
		if os.IsNotExist(err) {
			db, err = &DB{Version: 1, Settings: map[string]any{}}, nil
		}
		if err != nil {
			return err
		}
		now := time.Now().Format(time.RFC3339)
		who := userName + "@" + hostName
		for _, op := range req.Ops {
			switch op.Op {
			case "replace":
				var nd DB
				if err := json.Unmarshal(op.DB, &nd); err != nil {
					return fmt.Errorf("dati non validi: %w", err)
				}
				nd.Rev = db.Rev
				db = &nd
			case "settings":
				if db.Settings == nil {
					db.Settings = map[string]any{}
				}
				for k, v := range op.Rec {
					db.Settings[k] = v
				}
			case "put", "del":
				list := coll(db, op.Coll)
				if list == nil {
					return fmt.Errorf("collezione sconosciuta: %s", op.Coll)
				}
				id := op.ID
				if op.Op == "put" {
					id, _ = op.Rec["id"].(string)
					op.Rec["modIl"] = now
					op.Rec["modDa"] = who
				}
				if id == "" {
					continue
				}
				idx := -1
				for i, rec := range *list {
					if rid, _ := rec["id"].(string); rid == id {
						idx = i
						break
					}
				}
				if op.Op == "put" {
					if idx >= 0 {
						(*list)[idx] = op.Rec
					} else {
						*list = append(*list, op.Rec)
					}
				} else if idx >= 0 {
					*list = append((*list)[:idx], (*list)[idx+1:]...)
				}
			}
		}
		if db.Version == 0 {
			db.Version = 1
		}
		db.Rev++
		db.SalvatoIl = now
		db.SalvatoDa = who
		out, err = writeDB(dir, db)
		return err
	})
	mu.Unlock()
	if err != nil {
		logf("salvataggio fallito: %v", err)
		code := http.StatusInternalServerError
		if err == errBusy {
			code = http.StatusServiceUnavailable
		}
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}

func coll(db *DB, name string) *[]Rec {
	switch name {
	case "categorie":
		return &db.Categorie
	case "elementi":
		return &db.Elementi
	case "scadenze":
		return &db.Scadenze
	}
	return nil
}

func handleInfo(w http.ResponseWriter, r *http.Request) {
	dir := getDataDir()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"version":   appVersion,
		"dataDir":   dir,
		"dataPath":  filepath.Join(dir, dataFile),
		"exeDir":    exeDir,
		"autostart": autostartEnabled(),
		"windows":   isWindows,
		"utente":    userName + "@" + hostName,
		"online":    onlineUsers(),
		"fallback":  fallback,
		"log":       logPath,
	})
}

// POST /api/datadir {path, copia} : cambia la cartella dati e la ricorda nel .ini
func handleDataDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "metodo non consentito", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Path  string `json:"path"`
		Copia bool   `json:"copia"`
		Tutti bool   `json:"tutti"` // salva il .ini accanto all'exe (vale per tutti i PC che usano quell'exe)
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "richiesta non valida", http.StatusBadRequest)
		return
	}
	p := strings.Trim(strings.TrimSpace(req.Path), `"`)
	if p == "" {
		p = filepath.Join(exeDir, "dati")
	}
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, `\\`) {
		http.Error(w, "indica un percorso completo, es. \\\\SERVER\\Scadenze\\dati oppure Z:\\Scadenze\\dati", http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		http.Error(w, "cartella non raggiungibile: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !writable(p) {
		http.Error(w, "non hai i permessi di scrittura su questa cartella", http.StatusBadRequest)
		return
	}
	old := getDataDir()
	if req.Copia && !samePath(old, p) {
		if _, err := os.Stat(filepath.Join(p, dataFile)); os.IsNotExist(err) {
			if b, err := os.ReadFile(filepath.Join(old, dataFile)); err == nil {
				os.WriteFile(filepath.Join(p, dataFile), b, 0o644)
			}
		}
	}
	content := "; Cartella in cui si trovano i dati condivisi delle scadenze\r\ncartella_dati=" + p + "\r\n"
	iniTarget := userIniPath()
	if req.Tutti {
		iniTarget = filepath.Join(exeDir, iniFile)
	}
	if iniTarget != "" {
		os.MkdirAll(filepath.Dir(iniTarget), 0o755)
		if err := os.WriteFile(iniTarget, []byte(content), 0o644); err != nil {
			http.Error(w, "impossibile salvare l'impostazione: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if req.Tutti { // l'impostazione comune prevale: elimino quella personale
			if u := userIniPath(); u != "" {
				os.Remove(u)
			}
		}
	}
	os.Remove(presenceFile(old))
	setDataDir(p)
	fallback = false
	logf("cartella dati cambiata in %s", p)
	w.WriteHeader(http.StatusNoContent)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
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
	b, err := os.ReadFile(filepath.Join(getDataDir(), dataFile))
	if err != nil {
		return true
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
			ElementoID string          `json:"elementoId"`
			Data       string          `json:"data"`
			Preavviso  json.RawMessage `json:"preavviso"`
			Stato      string          `json:"stato"`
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
		var n int
		if json.Unmarshal(s.Preavviso, &n) == nil {
			p = n
		}
		if p < 30 {
			p = 30 // il pallino giallo segnala comunque tutto ciò che scade entro 30 giorni
		}
		if int(d.Sub(today).Hours()/24) <= p {
			return true
		}
	}
	return false
}
