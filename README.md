# CONTROLLO_SISTEM – Gestione scadenze ufficio

Programma Windows portabile (un solo `.exe`) per tenere sotto controllo le scadenze dell'ufficio:
automezzi (bollo, RCA, revisione, gomme, tagliandi), droni, PC, licenze software, corsi di
formazione e sicurezza del personale, impianti della sede, contratti e altro.
Categorie, campi e tipi di scadenza sono tutti personalizzabili.

**Versione 1.1 – multi PC:** il programma si mette in una cartella condivisa sul server e lo usano
più PC contemporaneamente sugli stessi dati (sincronizzazione automatica ogni pochi secondi,
elenco degli utenti collegati). In alto a destra un **pallino rosso** mostra le scadenze già passate
e un **pallino giallo** quelle entro 30 giorni: cliccandoli si apre l'elenco.

### Installazione in rete
1. Copia la cartella `ControlloScadenze` in una cartella condivisa del server, con permessi di lettura/scrittura per gli utenti (se la condivisione non esiste, un amministratore può crearla con `SERVER - Condividi questa cartella.bat`).
2. Su ogni PC apri la cartella dal server e fai doppio clic su `ControlloScadenze.exe` (senza "Esegui come amministratore"); il programma propone di creare l'icona sul desktop.
3. I dati vengono salvati nella sottocartella `dati` sul server. In alternativa, in *Impostazioni → Cartella dati condivisa* puoi indicare qualsiasi percorso di rete.

## Compilare l'eseguibile

Serve [Go](https://go.dev/dl/) 1.22 o successivo.

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o ControlloScadenze.exe .
```

## Struttura

- `main.go` – server locale (solo 127.0.0.1:47811), salvataggio dati e backup giornaliero
- `sys_windows.go` – apertura finestra (Edge/Chrome in modalità app), avvio automatico con Windows
- `sys_other.go` – equivalenti per Linux/macOS (per test)
- `SERVER - Condividi questa cartella.bat` + `setup_server.ps1` – crea la condivisione sul server (richiede amministratore)
- `web/index.html` – interfaccia completa (incorporata nell'eseguibile)

I dati vengono salvati in `dati/scadenze_dati.json` (o nella cartella indicata in `ControlloScadenze.ini`); copie giornaliere in `dati/backup/`.
Le modifiche sono inviate come operazioni sui singoli record e applicate sotto un file di blocco (`scadenze_dati.lock`), così più PC non si sovrascrivono.

## Download

Scarica [`ControlloScadenze.exe`](ControlloScadenze.exe) (pulsante "Download raw file"), mettilo in una cartella e avvialo con doppio clic.
Leggi anche [`LEGGIMI.txt`](LEGGIMI.txt).
