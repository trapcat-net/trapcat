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
function Blocked { (Get-NetFirewallRule -DisplayName 'Trapcat bans*' -ErrorAction SilentlyContinue | Get-NetFirewallAddressFilter).RemoteAddress }
function Service { Get-CimInstance Win32_Service -Filter "Name='Trapcat'" }

if (Test-Path $data) { throw "$data exists; this test would delete it" }
Set-NetFirewallProfile -All -Enabled True # CI runners have it off

# Somebody without rights made the folder before
function Plant([string]$path) {
    icacls $path /grant '*S-1-5-32-545:F' | Out-Null
    icacls $path /setowner '*S-1-5-32-545' | Out-Null
}
function Open([string]$path) {
    $acl = Get-Acl $path
    $acl.Owner -match 'Users$' -or ($acl.Access | Where-Object { "$($_.IdentityReference)" -match 'Users$|Everyone' })
}
New-Item -ItemType Directory $data | Out-Null
Plant $data
Check 'the folder is open to others' { Open $data }

Install '/USE=server', '/DECOY=2222', '/NEVER=198.51.100.9'
Check 'the service runs with few rights' { (Service).State -eq 'Running' -and (Service).StartName -match 'LocalService' -and (Service).StartMode -eq 'Auto' }
Check 'the API answers' { (Ask 'bans').use -eq 'server' } 15
Check 'other users cannot read the data' { -not (Open $data) -and -not (Open "$data\config.yaml") -and -not (Open "$data\trapcat.db") }
Check 'the firewall lets scanners reach the decoy port' { Get-NetFirewallRule -DisplayName 'Trapcat decoy port' }
Check 'the decoy port notices who connects' {
    $c = [Net.Sockets.TcpClient]::new('127.0.0.1', 2222); $c.Close()
    (Ask 'attempts').attempts | Where-Object service -eq honeypot
} 10
Check 'the lists are downloaded' { (Get-ChildItem "$data\lists" -File).Count -ge 4 } 90
Check 'the shortcut is there' { Test-Path "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\Trapcat.lnk" }

& $exe ban 203.0.113.7 --name Tom --reason cheating
Check 'a ban' { (Ask 'bans').bans[0].ip -eq '203.0.113.7' }
Check 'the ban blocks in the Windows firewall' { (Blocked) -contains '203.0.113.7' } 20
& $exe ban 203.0.113.8
& $exe ban 198.51.100.9
& $exe ban 2001:db8:1:2::5
Check 'more bans too' { (Blocked) -contains '203.0.113.8' -and "$(Blocked)" -match '2001:db8:1:2::' } 20
Check 'but never my own IP' { "$(Blocked)" -notmatch '198\.51\.100\.9' -and "$(& $exe firewall --show)" -match 'never_block' }
Check 'the window knows it' { $f = (Ask 'bans').firewall; $f.blocked -eq 3 -and -not $f.problem } 30
Set-NetFirewallProfile -Profile Public -Enabled False
Check 'the window says when Windows has its firewall off' { (Ask 'bans').firewall.problem -match 'turned off' } 40
Set-NetFirewallProfile -Profile Public -Enabled True

# As in docs/backup.md.
& $exe backup "$env:TEMP\trapcat-copy.db"
& $exe unban 203.0.113.7
Check 'the ban is gone' { (Blocked) -notcontains '203.0.113.7' } 20
& $exe service stop
Remove-Item "$data\trapcat.db-wal", "$data\trapcat.db-shm" -ErrorAction SilentlyContinue
Copy-Item "$env:TEMP\trapcat-copy.db" "$data\trapcat.db" -Force
Remove-Item "$env:TEMP\trapcat-copy.db"
& $exe service install
Check 'a copy brings the ban back' { (Ask 'bans').bans.ip -contains '203.0.113.7' } 20
Check 'and it blocks again' { (Blocked) -contains '203.0.113.7' } 20
Check 'other users cannot read the copied data' { -not (Open "$data\trapcat.db") }
Check 'and when it is on again' { -not (Ask 'bans').firewall.problem } 40
& $exe unban 203.0.113.8
& $exe unban 198.51.100.9
& $exe unban 2001:db8:1:2::5
Check 'an unban opens again' { (Blocked) -contains '203.0.113.7' -and (Blocked) -notcontains '203.0.113.8' } 20
Stop-Service 'Trapcat Firewall'
Check 'nothing stays blocked when it is stopped' { -not (Blocked) } 10
Start-Service 'Trapcat Firewall'
Check 'and it blocks again' { (Blocked) -contains '203.0.113.7' } 20
$agent = (Service).ProcessId
Get-Process trapcat | Stop-Process -Force
Check 'the firewall starts again after a crash' { (Get-Service 'Trapcat Firewall').Status -eq 'Running' -and (Service).ProcessId -ne $agent } 30
Check 'it starts again after a crash' { (Service).State -eq 'Running' -and (Ask 'bans').bans.Count -eq 1 } 30

$token = Token
Plant "$data\config.yaml"
Install '/USE=app'
Check 'an update closes an open config' { -not (Open "$data\config.yaml") }
Check 'an update keeps bans and token' { (Ask 'bans').use -eq 'app' -and (Ask 'bans').bans.Count -eq 1 -and (Token) -eq $token } 15

function Uninstall {
    Start-Process "$dir\uninstall.exe" '/S' # goes on in a copy of itself
    Check 'uninstall removes the program' { -not (Test-Path $dir) } 40
    Check 'and the service' { -not (Service) } 5
    Check 'and the firewall service' { -not (Get-Service 'Trapcat Firewall' -ErrorAction SilentlyContinue) } 5
    Check 'and nobody stays blocked' { -not (Blocked) } 5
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
New-Item -ItemType Directory -Force "$game lua\resources" | Out-Null
& $exe install-script "$game lua"
Check 'also one scripted in Lua' { (Test-Path "$game lua\resources\trapcat\server.lua") -and (Get-Content -Raw "$game lua\trapcat.cfg") -match (Token) }
Remove-Item -Recurse "$game lua"
New-Item -ItemType Directory -Force "$game java\plugins" | Out-Null
New-Item -ItemType File "$game java\server.properties" | Out-Null
& $exe install-script "$game java"
Check 'and one with plugins in Java' { (Test-Path "$game java\plugins\trapcat.jar") -and (Get-Content -Raw "$game java\plugins\Trapcat\config.yml") -match (Token) }
Remove-Item -Recurse "$game java"
Check 'a game server does not change the firewall' { -not (Get-Service 'Trapcat Firewall' -ErrorAction SilentlyContinue) }
Check 'the port is the one chosen' { (Get-Content -Raw "$data\config.yaml") -match 'port: 40001' -and (Ask 'bans').use -eq 'game' } 15
Uninstall
Remove-Item -Recurse $data, $game
Write-Host 'everything works'
