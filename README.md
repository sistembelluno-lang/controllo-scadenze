# CONTROLLO_SISTEM – Gestione scadenze ufficio

Programma Windows portabile (un solo `.exe`) per tenere sotto controllo le scadenze dell'ufficio:
automezzi (bollo, RCA, revisione, gomme, tagliandi), droni, PC, licenze software, corsi di
formazione e sicurezza del personale, impianti della sede, contratti e altro.
Categorie, campi e tipi di scadenza sono tutti personalizzabili.

## Compilare l'eseguibile

Serve [Go](https://go.dev/dl/) 1.22 o successivo.

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o ControlloScadenze.exe .
```

## Struttura

- `main.go` – server locale (solo 127.0.0.1:47811), salvataggio dati e backup giornaliero
- `sys_windows.go` – apertura finestra (Edge/Chrome in modalità app), avvio automatico con Windows
- `sys_other.go` – equivalenti per Linux/macOS (per test)
- `web/index.html` – interfaccia completa (incorporata nell'eseguibile)

I dati vengono salvati in `scadenze_dati.json` accanto all'eseguibile; copie giornaliere in `backup/`.

## Download

Scarica [`ControlloScadenze.exe`](ControlloScadenze.exe) (pulsante "Download raw file"), mettilo in una cartella e avvialo con doppio clic.
Leggi anche [`LEGGIMI.txt`](LEGGIMI.txt).
