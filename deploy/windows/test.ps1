# Installs, updates and removes Trapcat for real, and checks that it works.
# For a throw-away computer, such as a CI runner: it removes all data of Trapcat.
param([Parameter(Mandatory)][string]$Setup)
$ErrorActionPreference = 'Stop'
$dir = "$env:ProgramFiles\Trapcat"; $data = "$env:ProgramData\Trapcat"; $exe = "$dir\trapcat.exe"

function Check([string]$what, [scriptblock]$test, [int]$seconds = 0) {
    $end = (Get-Date).AddSeconds($seconds)
    while ($true) {
        $ok = $false; $why = ''
        try { $ok = [bool](& $test) } catch { $why = $_ }
        if ($ok) { Write-Host "ok    $what"; return }
        if ((Get-Date) -ge $end) { break }
        Start-Sleep -Milliseconds 500
    }
    Get-ChildItem -Recurse $data -ErrorAction SilentlyContinue | Format-Table LastWriteTime, Length, FullName | Out-Host
    Get-ScheduledTask 'Trapcat lists' -ErrorAction SilentlyContinue | Get-ScheduledTaskInfo | Format-List | Out-Host
    if (Test-Path $exe) { & $exe lists update | Out-Host }
    if (Test-Path "$data\trapcat.log") { Get-Content "$data\trapcat.log" -Tail 20 }
    throw "FAILED $what $why"
}
function Install([string[]]$options) {
    $p = Start-Process $Setup (@('/S') + $options) -PassThru -Wait
    Check "setup $options" { $p.ExitCode -eq 0 }
}
function Token { [regex]::Match((Get-Content -Raw "$data\config.yaml"), '(?m)^  token: (\w+)').Groups[1].Value }
function Ask([string]$path) { Invoke-RestMethod "http://127.0.0.1:8787/v1/$path" -Headers @{ Authorization = "Bearer $(Token)" } }
function Service { Get-CimInstance Win32_Service -Filter "Name='Trapcat'" }

if (Test-Path $data) { throw "$data exists; this test would delete it" }

Install '/USE=server', '/DECOY=2222'
Check 'the service runs with few rights' { (Service).State -eq 'Running' -and (Service).StartName -match 'LocalService' -and (Service).StartMode -eq 'Auto' }
Check 'the API answers' { (Ask 'bans').use -eq 'server' } 15
Check 'other users cannot read the data' { -not ((Get-Acl "$data\config.yaml").Access | Where-Object { "$($_.IdentityReference)" -match 'Users$|Everyone' }) }
Check 'the firewall lets scanners reach the decoy port' { Get-NetFirewallRule -DisplayName 'Trapcat decoy port' }
Check 'the decoy port notices who connects' {
    $c = [Net.Sockets.TcpClient]::new('127.0.0.1', 2222); $c.Close()
    (Ask 'attempts').attempts | Where-Object service -eq honeypot
} 10
Check 'the lists are downloaded' { (Get-ChildItem "$data\lists" -File).Count -ge 4 } 90
Check 'the shortcut is there' { Test-Path "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\Trapcat.lnk" }

& $exe ban 203.0.113.7 --name Tom --reason cheating
Check 'a ban' { (Ask 'bans').bans[0].ip -eq '203.0.113.7' }
Get-Process trapcat | Stop-Process -Force
Check 'it starts again after a crash' { (Service).State -eq 'Running' -and (Ask 'bans').bans.Count -eq 1 } 30

$token = Token
Install '/USE=app'
Check 'an update keeps bans and token' { (Ask 'bans').use -eq 'app' -and (Ask 'bans').bans.Count -eq 1 -and (Token) -eq $token } 15

function Uninstall {
    Start-Process "$dir\uninstall.exe" '/S' # goes on in a copy of itself
    Check 'uninstall removes the program' { -not (Test-Path $dir) } 40
    Check 'and the service' { -not (Service) } 5
    Check 'and the task' { -not (Get-ScheduledTask 'Trapcat lists' -ErrorAction SilentlyContinue) } 5
    Check 'and the firewall rule' { -not (Get-NetFirewallRule -DisplayName 'Trapcat decoy port' -ErrorAction SilentlyContinue) } 5
    Check 'but not the bans' { Test-Path "$data\trapcat.db" }
}
Uninstall
Remove-Item -Recurse $data

$game = Join-Path ([IO.Path]::GetTempPath()) 'my game server'
New-Item -ItemType Directory -Force "$game\filterscripts" | Out-Null
Install '/USE=game', '/PORT=40001', "`"/SCRIPT=$game`""
Check 'a game server gets the script' { (Test-Path "$game\filterscripts\trapcat.amx") -and (Get-Content -Raw "$game\scriptfiles\trapcat.ini") -match (Token) }
Check 'the port is the one chosen' { (Get-Content -Raw "$data\config.yaml") -match 'port: 40001' -and (Ask 'bans').use -eq 'game' } 15
Uninstall
Remove-Item -Recurse $data, $game
Write-Host 'everything works'
