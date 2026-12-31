; Setup for Windows. Built by build.sh, tested by test.ps1.
; Without questions: setup.exe /S [/USE=game|app|server] [/PORT=40000] [/DECOY=2222] [/FIREWALL=0|1] [/NEVER=your own IP] [/SCRIPT=game server folder] [/D=folder]
Unicode true
SetCompressor /SOLID lzma
!include MUI2.nsh
!include nsDialogs.nsh
!include LogicLib.nsh
!include FileFunc.nsh
!include WordFunc.nsh
!include x64.nsh

!ifndef LEVEL
  !define LEVEL admin
!endif
!define DATA "$APPDATA\Trapcat" ; C:\ProgramData\Trapcat, for all users
!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\Trapcat"
!define RULE "Trapcat decoy port"
!define TASK "Trapcat lists"

Name "Trapcat"
Caption "Trapcat Build ${BUILD} Setup"
BrandingText "Trapcat Build ${BUILD}"
OutFile "${OUT}"
InstallDir "$PROGRAMFILES64\Trapcat"
RequestExecutionLevel ${LEVEL}
ShowInstDetails show
ShowUninstDetails show
SetOverwrite on

Var Use       ; game, app or server
Var Custom    ; 1 if the person picks each part
Var Port
Var Protocol
Var Decoy     ; port, 0 is off
Var Lists     ; 1 or 0
Var Trial     ; 1 or 0
Var Firewall  ; 1: a ban blocks the IP in the Windows firewall
Var Never     ; the admin's own IP, may be empty
Var Script    ; folder of a game server, may be empty
Var Existing  ; 1 if there is a config already
Var Failed    ; what did not work

Var Radio1
Var Radio2
Var Radio3
Var Radio4
Var PortBox
Var ProtocolBox
Var DecoyBox
Var DecoyCheck
Var ListsCheck
Var TrialCheck
Var ScriptBox
Var GameCheck
Var FirewallCheck
Var NeverBox

!define MUI_ICON "..\..\cmd\trapcat-gui\trapcat.ico"
!define MUI_UNICON "..\..\cmd\trapcat-gui\trapcat.ico"
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "header.bmp"
!define MUI_HEADERIMAGE_UNBITMAP "header.bmp"
!define MUI_WELCOMEFINISHPAGE_BITMAP "side.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "side.bmp"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_NOAUTOCLOSE

!define MUI_WELCOMEPAGE_TITLE "Welcome to Trapcat Build ${BUILD}"
!define MUI_WELCOMEPAGE_TEXT "Trapcat stops banned users from coming back, even with a new IP or VPN.$\r$\n$\r$\nThis installs Trapcat, which runs in the background, and the admin window.$\r$\n$\r$\nClick Next to continue."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\..\LICENSE"
Page custom UsePage UsePageLeave
Page custom PartsPage PartsPageLeave
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_PAGE_CUSTOMFUNCTION_PRE FinishPre
!define MUI_FINISHPAGE_TITLE "Trapcat is installed"
!define MUI_FINISHPAGE_TEXT "$Failed"
!define MUI_FINISHPAGE_TEXT_LARGE
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open the admin window"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenWindow
!define MUI_FINISHPAGE_SHOWREADME
!define MUI_FINISHPAGE_SHOWREADME_TEXT "Put an icon on the desktop"
!define MUI_FINISHPAGE_SHOWREADME_FUNCTION DesktopIcon
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE English

VIProductVersion "0.0.${BUILD}.0"
VIAddVersionKey ProductName "Trapcat"
VIAddVersionKey CompanyName "trapcat-net"
VIAddVersionKey FileDescription "Trapcat setup"
VIAddVersionKey FileVersion "Build ${BUILD}"
VIAddVersionKey LegalCopyright "AGPL-3.0"

; ---- Start ----

; GetWord cuts what follows a space. GetOptions does not see where the next
; option starts if that is in quotation marks: /PORT=1 "/SCRIPT=C:\my server".
!macro GetWord TEXT VAR
  ${WordFind} "${TEXT}" " " "+1" ${VAR}
!macroend
!define GetWord "!insertmacro GetWord"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "Trapcat needs a 64-bit Windows." /SD IDOK
    Abort
  ${EndIf}
  SetShellVarContext all
  StrCpy $Use game
  StrCpy $Lists 1
  StrCpy $Existing 0
  ${If} ${FileExists} "${DATA}\config.yaml"
    StrCpy $Existing 1
  ${EndIf}
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/USE=" $1
  ${IfNot} ${Errors}
    ${GetWord} $1 $Use
  ${EndIf}
  Call UsualParts
  ClearErrors
  ${GetOptions} $0 "/PORT=" $1
  ${IfNot} ${Errors}
    ${GetWord} $1 $Port
  ${EndIf}
  ClearErrors
  ${GetOptions} $0 "/DECOY=" $1
  ${IfNot} ${Errors}
    ${GetWord} $1 $Decoy
  ${EndIf}
  ClearErrors
  ${GetOptions} $0 "/FIREWALL=" $1
  ${IfNot} ${Errors}
    ${GetWord} $1 $Firewall
  ${EndIf}
  ClearErrors
  ${GetOptions} $0 "/NEVER=" $1
  ${IfNot} ${Errors}
    ${GetWord} $1 $Never
  ${EndIf}
  ClearErrors
  ${GetOptions} $0 "/SCRIPT=" $1
  ${IfNot} ${Errors}
    StrCpy $Script $1
  ${EndIf}
  ClearErrors
  ${WordFind2X} '$0"' '"/SCRIPT=' '"' "E+1" $1 ; PowerShell writes it like this
  ${IfNot} ${Errors}
    StrCpy $Script $1
  ${EndIf}
FunctionEnd

; UsualParts sets what is normal for $Use.
Function UsualParts
  StrCpy $Decoy 0
  StrCpy $Protocol tcp
  StrCpy $Firewall 0
  ${If} $Use == game
    StrCpy $Port 40000
    StrCpy $Protocol udp
  ${ElseIf} $Use == app
    StrCpy $Port 443
  ${Else}
    StrCpy $Port 22
    StrCpy $Decoy 2222
    StrCpy $Firewall 1
  ${EndIf}
FunctionEnd

; ---- What do you protect? ----

!macro Choice VAR Y TITLE TEXT
  ${NSD_CreateRadioButton} 0 ${Y}u 100% 10u "${TITLE}"
  Pop ${VAR}
  SendMessage ${VAR} ${WM_SETFONT} $9 1
  IntOp $8 ${Y} + 11
  ${NSD_CreateLabel} 12u $8u 95% 18u "${TEXT}"
  Pop $0
!macroend

Function UsePage
  !insertmacro MUI_HEADER_TEXT "What do you protect?" "You can change this later in the admin window, under File, Settings."
  nsDialogs::Create 1018
  Pop $0
  CreateFont $9 "$(^Font)" "$(^FontSize)" 700
  !insertmacro Choice $Radio1 0 "&Game server" "Everything: who is online, kick, cooldown, ban, and commands in the game."
  !insertmacro Choice $Radio2 32 "&Website or app" "For anything with user accounts. It asks Trapcat about each user, which takes a little programming."
  !insertmacro Choice $Radio3 64 "&Cloud server" "Shows who scans your server, and a ban blocks the IP on the whole server. It knows only IPs."
  !insertmacro Choice $Radio4 96 "C&ustom" "Choose each part yourself."
  ${If} $Existing = 1
    ${NSD_CreateLabel} 0 126u 100% 14u "Trapcat was here before. Your bans and other settings are kept."
    Pop $0
    EnableWindow $Radio4 0
  ${EndIf}
  ${If} $Custom == 1
    ${NSD_Check} $Radio4
  ${ElseIf} $Use == app
    ${NSD_Check} $Radio2
  ${ElseIf} $Use == server
    ${NSD_Check} $Radio3
  ${Else}
    ${NSD_Check} $Radio1
  ${EndIf}
  nsDialogs::Show
FunctionEnd

Function UsePageLeave
  StrCpy $1 "$Use$Custom" ; before
  StrCpy $Custom 0
  ${NSD_GetState} $Radio1 $0
  ${If} $0 = ${BST_CHECKED}
    StrCpy $Use game
  ${EndIf}
  ${NSD_GetState} $Radio2 $0
  ${If} $0 = ${BST_CHECKED}
    StrCpy $Use app
  ${EndIf}
  ${NSD_GetState} $Radio3 $0
  ${If} $0 = ${BST_CHECKED}
    StrCpy $Use server
  ${EndIf}
  ${NSD_GetState} $Radio4 $0
  ${If} $0 = ${BST_CHECKED}
    StrCpy $Custom 1
  ${EndIf}
  ${If} "$Use$Custom" != $1 ; otherwise keep what was typed on the next page
    Call UsualParts
  ${EndIf}
FunctionEnd

; ---- Ports and parts ----

Function PartsPage
  ${If} $Existing = 1
    Abort ; the config has all of this
  ${EndIf}
  !insertmacro MUI_HEADER_TEXT "Settings" "If you are not sure, leave everything as it is."
  nsDialogs::Create 1018
  Pop $0
  StrCpy $PortBox 0
  StrCpy $ProtocolBox 0
  StrCpy $DecoyBox 0
  StrCpy $DecoyCheck 0
  StrCpy $ListsCheck 0
  StrCpy $TrialCheck 0
  StrCpy $ScriptBox 0
  StrCpy $GameCheck 0
  StrCpy $FirewallCheck 0
  StrCpy $NeverBox 0

  ${If} $Custom = 1
    ${NSD_CreateLabel} 0 2u 90u 10u "Port you protect:"
    Pop $0
    ${NSD_CreateNumber} 95u 0 40u 12u $Port
    Pop $PortBox
    ${NSD_CreateDropList} 140u 0 40u 40u ""
    Pop $ProtocolBox
    ${NSD_CB_AddString} $ProtocolBox tcp
    ${NSD_CB_AddString} $ProtocolBox udp
    ${NSD_CB_SelectString} $ProtocolBox $Protocol
    ${NSD_CreateCheckbox} 0 22u 100% 10u "&Game tools in the admin window: who is online, kick, cooldown"
    Pop $GameCheck
    ${If} $Use == game
      ${NSD_Check} $GameCheck
    ${EndIf}
    ${NSD_CreateCheckbox} 0 38u 100% 10u "Check &VPN, datacenter and Tor lists (downloaded every day)"
    Pop $ListsCheck
    ${If} $Lists = 1
      ${NSD_Check} $ListsCheck
    ${EndIf}
    ${NSD_CreateCheckbox} 0 54u 140u 10u "&Decoy port, to notice scanners:"
    Pop $DecoyCheck
    StrCpy $1 $Decoy
    ${If} $Decoy <> 0
      ${NSD_Check} $DecoyCheck
    ${Else}
      StrCpy $1 2222
    ${EndIf}
    ${NSD_CreateNumber} 145u 53u 40u 12u $1
    Pop $DecoyBox
    ${NSD_CreateLabel} 12u 66u 95% 10u "A port that nothing real uses. Setup opens it in the Windows firewall."
    Pop $0
    StrCpy $3 80
    Call FirewallParts
    StrCpy $2 112
  ${ElseIf} $Use == server
    ${NSD_CreateLabel} 0 2u 90u 10u "Decoy port:"
    Pop $0
    ${NSD_CreateNumber} 95u 0 40u 12u $Decoy
    Pop $DecoyBox
    ${NSD_CreateLabel} 0 18u 100% 36u "Whoever connects to this port is most likely scanning your server. Trapcat lists them in the admin window and wastes their time. Use a port that nothing real on this computer uses. Setup opens it in the Windows firewall."
    Pop $0
    StrCpy $3 60
    Call FirewallParts
    ${NSD_CreateLabel} 12u 90u 95% 20u "Write your own IP here if you reach this computer over the internet, so that you never lock yourself out. You find it on a page such as ifconfig.me."
    Pop $0
    StrCpy $2 0
  ${Else}
    StrCpy $1 "Port of your website or app:"
    ${If} $Use == game
      StrCpy $1 "Port of your game server:"
    ${EndIf}
    ${NSD_CreateLabel} 0 2u 110u 10u $1
    Pop $0
    ${NSD_CreateNumber} 115u 0 40u 12u $Port
    Pop $PortBox
    ${NSD_CreateLabel} 160u 2u 100u 10u "($Protocol)"
    Pop $0
    StrCpy $2 22
    ${If} $Use == game
      ${NSD_CreateLabel} 0 22u 100% 18u "Folder of your game server, if it is on this computer: in Pawn or Lua, or with plugins in Java or .amxx plugins. Setup copies the ready-made script into it. Leave it empty if you are not sure."
      Pop $0
      ${NSD_CreateDirRequest} 0 43u 230u 12u $Script
      Pop $ScriptBox
      ${NSD_CreateBrowseButton} 235u 42u 60u 14u "B&rowse..."
      Pop $0
      ${NSD_OnClick} $0 BrowseScript
      StrCpy $2 66
    ${EndIf}
  ${EndIf}
  ${If} $2 <> 0
    ${NSD_CreateCheckbox} 0 $2u 100% 10u "&Only report at first, and let everybody in"
    Pop $TrialCheck
    ${If} $Trial = 1
      ${NSD_Check} $TrialCheck
    ${EndIf}
    IntOp $2 $2 + 11
    ${NSD_CreateLabel} 12u $2u 95% 18u "To see whom Trapcat would block before it does. Turn it off later with actions: trial: false in the config."
    Pop $0
  ${EndIf}
  nsDialogs::Show
FunctionEnd

; FirewallParts asks about the firewall, $3 units from the top.
Function FirewallParts
  ${NSD_CreateCheckbox} 0 $3u 100% 10u "A &ban blocks the IP on this whole computer, in the Windows firewall"
  Pop $FirewallCheck
  ${If} $Firewall = 1
    ${NSD_Check} $FirewallCheck
  ${EndIf}
  IntOp $3 $3 + 14
  ${NSD_CreateLabel} 12u $3u 120u 10u "Never block this IP (your own):"
  Pop $0
  IntOp $3 $3 - 1
  ${NSD_CreateText} 135u $3u 110u 12u $Never
  Pop $NeverBox
FunctionEnd

Function BrowseScript
  Pop $0
  ${NSD_GetText} $ScriptBox $1
  nsDialogs::SelectFolderDialog "Folder of your game server" $1
  Pop $1
  ${If} $1 != error
    ${NSD_SetText} $ScriptBox $1
  ${EndIf}
FunctionEnd

; CheckPort shows a message and stays on the page if $1 is no port.
Function CheckPort
  ${If} $1 < 1
  ${OrIf} $1 > 65535
    MessageBox MB_ICONEXCLAMATION "A port is a number from 1 to 65535."
    Abort
  ${EndIf}
FunctionEnd

Function PartsPageLeave
  ${If} $PortBox <> 0
    ${NSD_GetText} $PortBox $1
    Call CheckPort
    StrCpy $Port $1
  ${EndIf}
  ${If} $ProtocolBox <> 0
    ${NSD_GetText} $ProtocolBox $Protocol
  ${EndIf}
  ${If} $ListsCheck <> 0
    ${NSD_GetState} $ListsCheck $Lists
  ${EndIf}
  ${If} $TrialCheck <> 0
    ${NSD_GetState} $TrialCheck $Trial
  ${EndIf}
  ${If} $FirewallCheck <> 0
    ${NSD_GetState} $FirewallCheck $Firewall
    ${NSD_GetText} $NeverBox $Never
    ${WordReplace} $Never " " "" "+" $Never
    ${StrFilter} $Never "1" ".:/,abcdefABCDEF" "" $1 ; only what an IP is made of
    ${If} $1 != $Never
      MessageBox MB_ICONEXCLAMATION "This is not an IP address. An example: 203.0.113.7"
      Abort
    ${EndIf}
  ${EndIf}
  ${If} $GameCheck <> 0
    ${NSD_GetState} $GameCheck $0
    StrCpy $Use app
    ${If} $0 = ${BST_CHECKED}
      StrCpy $Use game
    ${EndIf}
  ${EndIf}
  ${If} $DecoyBox <> 0
    StrCpy $0 ${BST_CHECKED}
    ${If} $DecoyCheck <> 0
      ${NSD_GetState} $DecoyCheck $0
    ${EndIf}
    StrCpy $Decoy 0
    ${If} $0 = ${BST_CHECKED}
      ${NSD_GetText} $DecoyBox $1
      Call CheckPort
      ${If} $1 = $Port
      ${AndIf} $Protocol == tcp
        MessageBox MB_ICONEXCLAMATION "The decoy port must be another one than the port you protect."
        Abort
      ${EndIf}
      StrCpy $Decoy $1
    ${EndIf}
  ${EndIf}
  ${If} $ScriptBox <> 0
    ${NSD_GetText} $ScriptBox $Script
    ${If} $Script != ""
    ${AndIfNot} ${FileExists} "$Script\filterscripts\*.*"
    ${AndIfNot} ${FileExists} "$Script\scriptfiles\*.*"
    ${AndIfNot} ${FileExists} "$Script\resources\*.*"
    ${AndIfNot} ${FileExists} "$Script\server.properties"
    ${AndIfNot} ${FileExists} "$Script\cstrike\addons\amxmodx\*.*"
      MessageBox MB_ICONEXCLAMATION "Trapcat has no script for the game server in this folder: it has no filterscripts, no resources folder, no server.properties and no addons\amxmodx. Pick another one, or leave it empty."
      Abort
    ${EndIf}
  ${EndIf}
FunctionEnd

; StopAll ends everything that runs from the folder, because Windows cannot
; replace or delete a program that runs.
!macro StopAll UN
Function ${UN}StopAll
  nsExec::ExecToLog '"$SYSDIR\schtasks.exe" /end /tn "${TASK}"' ; it may be downloading lists
  Pop $0
  nsExec::ExecToLog '"$INSTDIR\trapcat.exe" service stop'
  Pop $0
  ${For} $1 1 20
    ClearErrors
    FileOpen $0 "$INSTDIR\trapcat.exe" a ; works only if it does not run
    ${IfNot} ${Errors}
      FileClose $0
      ${Break}
    ${EndIf}
    Sleep 500
  ${Next}
FunctionEnd
!macroend
!insertmacro StopAll ""
!insertmacro StopAll "un."

; ---- Install ----

; Do runs a command and notes for the last page if it fails.
!macro TakeOver PATH
  ${If} ${FileExists} "${PATH}"
    !insertmacro Do "Taking over ${PATH}" '"$SYSDIR\icacls.exe" "${PATH}" /setowner *S-1-5-32-544 /L'
    !insertmacro Do "Resetting the rights of ${PATH}" '"$SYSDIR\icacls.exe" "${PATH}" /reset /L'
  ${EndIf}
!macroend

!macro Do WHAT COMMAND
  DetailPrint "${WHAT}..."
  nsExec::ExecToLog '${COMMAND}'
  Pop $0
  ${If} $0 != 0
    StrCpy $Failed "$Failed${WHAT}: failed.$\r$\n"
  ${EndIf}
!macroend

Section
  SetShellVarContext all
  StrCpy $Failed ""
  ${If} ${FileExists} "$INSTDIR\trapcat.exe"
    DetailPrint "Stopping the old Trapcat..."
    Call StopAll
  ${EndIf}
  SetOutPath $INSTDIR
  File "/oname=trapcat.exe" "${AGENT}"
  File "/oname=trapcat-gui.exe" "${WINDOW}"
  File ..\..\LICENSE
  File ..\..\COMMANDS.txt
  File /oname=example-config.yaml ..\..\configs\trapcat.example.yaml
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Trapcat.lnk" "$INSTDIR\trapcat-gui.exe" '--config "${DATA}\config.yaml"'
  WriteRegStr HKLM "${UNINSTALL}" DisplayName "Trapcat"
  WriteRegStr HKLM "${UNINSTALL}" DisplayVersion "Build ${BUILD}"
  WriteRegStr HKLM "${UNINSTALL}" Publisher "trapcat-net"
  WriteRegStr HKLM "${UNINSTALL}" DisplayIcon "$INSTDIR\trapcat-gui.exe"
  WriteRegStr HKLM "${UNINSTALL}" URLInfoAbout "https://github.com/trapcat-net/trapcat"
  WriteRegStr HKLM "${UNINSTALL}" UninstallString '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKLM "${UNINSTALL}" QuietUninstallString '"$INSTDIR\uninstall.exe" /S'
  WriteRegStr HKLM "${UNINSTALL}" InstallLocation "$INSTDIR"
  WriteRegDWORD HKLM "${UNINSTALL}" NoModify 1
  WriteRegDWORD HKLM "${UNINSTALL}" NoRepair 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKLM "${UNINSTALL}" EstimatedSize $0

  ; The config holds the token and the database holds IPs, so other users of
  ; the computer must not read them. Before anything is written there:
  ; Windows (S-1-5-18) and administrators (S-1-5-32-544) may do everything,
  ; the service (S-1-5-19) and the person who installs may read and write.
  ; Somebody without rights could have made the folder, or a file in it, before:
  ; then it is theirs, and what they allowed there goes away first. Not with /T,
  ; which would follow a link to another folder.
  CreateDirectory "${DATA}"
  !insertmacro TakeOver "${DATA}"
  System::Call "advapi32::GetUserName(t .r1, *i ${NSIS_MAX_STRLEN})"
  !insertmacro Do "Protecting the data folder" '"$SYSDIR\icacls.exe" "${DATA}" /inheritance:r /grant:r *S-1-5-18:(OI)(CI)F *S-1-5-32-544:(OI)(CI)F *S-1-5-19:(OI)(CI)M "$1:(OI)(CI)M"'
  !insertmacro TakeOver "${DATA}\config.yaml"
  !insertmacro TakeOver "${DATA}\trapcat.db"

  StrCpy $2 ""
  ${If} $Existing <> 1 ; those are only for a new config
    StrCpy $2 "--port $Port --protocol $Protocol --decoy-port $Decoy"
    ${If} $Use == server
      StrCpy $2 "--decoy-port $Decoy"
    ${EndIf}
    ${If} $Lists <> 1
      StrCpy $2 "$2 --no-lists"
    ${EndIf}
    ${If} $Trial = 1
      StrCpy $2 "$2 --trial"
    ${EndIf}
    ${If} $Firewall = 1
      StrCpy $2 "$2 --firewall"
      ${If} $Never != ""
        StrCpy $2 '$2 --never-block "$Never"'
      ${EndIf}
    ${Else}
      StrCpy $2 "$2 --firewall=false"
    ${EndIf}
  ${EndIf}
  !insertmacro Do "Writing the settings" '"$INSTDIR\trapcat.exe" setup --use $Use $2'
  ${If} $Existing <> 1
  ${AndIf} $Decoy <> 0
    nsExec::ExecToLog '"$SYSDIR\netsh.exe" advfirewall firewall delete rule name="${RULE}"'
    Pop $0
    !insertmacro Do "Opening the decoy port" '"$SYSDIR\netsh.exe" advfirewall firewall add rule name="${RULE}" dir=in action=allow protocol=TCP localport=$Decoy program="$INSTDIR\trapcat.exe"'
  ${EndIf}
  !insertmacro Do "Starting Trapcat" '"$INSTDIR\trapcat.exe" service install'
  !insertmacro Do "Planning the daily download of lists" '"$SYSDIR\schtasks.exe" /create /f /tn "${TASK}" /sc daily /ru "NT AUTHORITY\LOCAL SERVICE" /tr "\"$INSTDIR\trapcat.exe\" lists update"'
  !insertmacro Do "Downloading the lists in the background" '"$SYSDIR\schtasks.exe" /run /tn "${TASK}"'
  ${If} $Script != ""
    !insertmacro Do "Copying the script to your game server" '"$INSTDIR\trapcat.exe" install-script "$Script"'
  ${EndIf}
  ${If} $Failed != ""
    SetErrorLevel 1
  ${EndIf}
SectionEnd

; ---- Last page ----

Function FinishPre
  ${If} $Failed != ""
    StrCpy $Failed "Not everything worked:$\r$\n$\r$\n$Failed$\r$\nThe details are on the page before. You can run this setup again."
    Return
  ${EndIf}
  StrCpy $Failed "Trapcat runs in the background, also after a restart."
  ${If} $Existing = 1
    Return
  ${EndIf}
  ${If} $Use == game
    ${If} $Script != ""
    ${AndIf} ${FileExists} "$Script\resources\*.*"
      StrCpy $Failed "$Failed$\r$\n$\r$\nNext: turn the script on. Add this line to server.cfg: exec trapcat.cfg$\r$\nThen restart the game server."
    ${ElseIf} $Script != ""
      StrCpy $Failed "$Failed$\r$\n$\r$\nNext: turn the script on. In server.cfg, add trapcat to the line that starts with filterscripts. In config.json, add filterscripts/trapcat to side_scripts. Then restart the game server."
    ${Else}
      StrCpy $Failed "$Failed$\r$\n$\r$\nNext: connect your game server. See github.com/trapcat-net/trapcat, under Connect your service."
    ${EndIf}
  ${ElseIf} $Use == app
    StrCpy $Failed "$Failed$\r$\n$\r$\nNext: let your website or app ask Trapcat about each user. See github.com/trapcat-net/trapcat, under Connect your service."
  ${Else}
    StrCpy $Failed "$Failed$\r$\n$\r$\nWho connects to the decoy port appears in the admin window, where you can ban them."
  ${EndIf}
FunctionEnd

; Setup is an administrator. Explorer opens the window as the normal user.
Function OpenWindow
  Exec '"$WINDIR\explorer.exe" "$SMPROGRAMS\Trapcat.lnk"'
FunctionEnd

Function DesktopIcon
  CreateShortcut "$DESKTOP\Trapcat.lnk" "$INSTDIR\trapcat-gui.exe" '--config "${DATA}\config.yaml"'
FunctionEnd

; ---- Uninstall ----

Section Uninstall
  SetShellVarContext all
  Call un.StopAll
  nsExec::ExecToLog '"$INSTDIR\trapcat.exe" service remove'
  Pop $0
  nsExec::ExecToLog '"$SYSDIR\schtasks.exe" /delete /f /tn "${TASK}"'
  Pop $0
  nsExec::ExecToLog '"$SYSDIR\netsh.exe" advfirewall firewall delete rule name="${RULE}"'
  Pop $0
  Delete "$INSTDIR\trapcat.exe"
  Delete "$INSTDIR\trapcat-gui.exe"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\COMMANDS.txt"
  Delete "$INSTDIR\example-config.yaml"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Trapcat.lnk"
  Delete "$DESKTOP\Trapcat.lnk"
  DeleteRegKey HKLM "${UNINSTALL}"
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Also delete your bans and settings?$\r$\n$\r$\nChoose No if you want to install Trapcat again later." /SD IDNO IDNO keep
  RMDir /r "${DATA}"
  keep:
SectionEnd
