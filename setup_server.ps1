# =====================================================================
#  CONTROLLO_SISTEM - Condivide in rete la cartella del programma
#  Da eseguire SUL SERVER (lo avvia il file "SERVER - Condividi questa cartella.bat")
# =====================================================================
$ErrorActionPreference = 'Stop'
$cartella  = $PSScriptRoot
$nomeShare = 'ControlloScadenze'

Write-Host ''
Write-Host '=== CONTROLLO_SISTEM - Creazione cartella condivisa ===' -ForegroundColor Cyan
Write-Host "Cartella da condividere : $cartella"
Write-Host "Nome condivisione       : $nomeShare"
Write-Host ''

if ($cartella.StartsWith('\\')) {
    Write-Host 'ERRORE: questo script va eseguito SUL SERVER, da una cartella del server (es. C:\ControlloScadenze),' -ForegroundColor Red
    Write-Host '        non da un percorso di rete.' -ForegroundColor Red
    exit 1
}
if (-not (Test-Path (Join-Path $cartella 'ControlloScadenze.exe'))) {
    Write-Host 'ERRORE: in questa cartella non trovo ControlloScadenze.exe.' -ForegroundColor Red
    exit 1
}

# 1) cartella dei dati
New-Item -ItemType Directory -Force -Path (Join-Path $cartella 'dati') | Out-Null
Write-Host '[1/4] Cartella "dati" pronta.' -ForegroundColor Green

# 2) permessi NTFS: Utenti autenticati = Modifica (SID universale, funziona con Windows in qualsiasi lingua)
& icacls.exe "$cartella" /grant '*S-1-5-11:(OI)(CI)M' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Impossibile impostare i permessi della cartella (icacls).' }
Write-Host '[2/4] Permessi impostati: "Utenti autenticati" possono leggere e scrivere.' -ForegroundColor Green

# 3) condivisione di rete
$utentiAut = (New-Object Security.Principal.SecurityIdentifier 'S-1-5-11').Translate([Security.Principal.NTAccount]).Value
$admin     = (New-Object Security.Principal.SecurityIdentifier 'S-1-5-32-544').Translate([Security.Principal.NTAccount]).Value
$esistente = Get-SmbShare -Name $nomeShare -ErrorAction SilentlyContinue
if ($esistente) {
    if ($esistente.Path -ne $cartella) {
        throw "Esiste gia' una condivisione '$nomeShare' che punta a $($esistente.Path). Eliminala o rinominala e riprova."
    }
    Grant-SmbShareAccess -Name $nomeShare -AccountName $utentiAut -AccessRight Change -Force | Out-Null
    Write-Host '[3/4] La condivisione esisteva gia'': permessi aggiornati.' -ForegroundColor Green
} else {
    New-SmbShare -Name $nomeShare -Path $cartella -ChangeAccess $utentiAut -FullAccess $admin `
        -Description 'CONTROLLO_SISTEM - Gestione scadenze' | Out-Null
    Write-Host '[3/4] Condivisione creata.' -ForegroundColor Green
}

# 4) firewall: abilita "Condivisione file e stampanti" (gruppo identificato in modo indipendente dalla lingua)
try {
    Get-NetFirewallRule -ErrorAction Stop | Where-Object { $_.Group -eq '@FirewallAPI.dll,-28502' } |
        Enable-NetFirewallRule -ErrorAction Stop
    Write-Host '[4/4] Firewall: "Condivisione file e stampanti" abilitata.' -ForegroundColor Green
} catch {
    Write-Host '[4/4] Firewall non modificato (controllalo a mano se i PC non vedono la cartella).' -ForegroundColor Yellow
}

$percorso = "\\$env:COMPUTERNAME\$nomeShare"
Write-Host ''
Write-Host '=====================================================================' -ForegroundColor Cyan
Write-Host ' FATTO! Percorso da usare su ogni PC:' -ForegroundColor Cyan
Write-Host ''
Write-Host "     $percorso" -ForegroundColor White
Write-Host ''
Write-Host ' Su ogni PC: tasto Windows + R, scrivi il percorso qui sopra, INVIO,'
Write-Host ' poi doppio clic su "Installa su questo PC.bat".'
Write-Host '=====================================================================' -ForegroundColor Cyan
try { Set-Clipboard -Value $percorso; Write-Host '(Il percorso e'' stato copiato negli appunti.)' } catch {}
