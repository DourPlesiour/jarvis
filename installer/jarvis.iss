; Jarvis - PC Control Center: the part of the setup program that makes a first
; installation and the uninstaller (Inno Setup 6). People never see this one:
; cmd\jarvis-setup shows its own window and runs it silently.
; Build: ISCC.exe installer\jarvis.iss   (expects build\out\Jarvis.exe)

#ifndef AppName
  #define AppName "Jarvis"
#endif
#define AppFullName "Jarvis - PC Control Center"
#ifndef AppVersion
  #define AppVersion "5.0.0"
#endif
; another id is only for tests, so they never touch a real installation
#ifndef AppGuid
  #define AppGuid "6F1C2B7A-3E44-4C59-9C1B-7D2A9E1F4A10"
#endif
#define AppExe "Jarvis.exe"
#define FirewallRule "Jarvis Wireless Transfer"

[Setup]
AppId={{{#AppGuid}}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppFullName} {#AppVersion}
AppPublisher=Jarvis contributors
AppComments=Personal Windows productivity and system-management suite
DefaultDirName={autopf}\{#AppName}
DefaultGroupName={#AppName}
DisableDirPage=no
DisableProgramGroupPage=yes
; Lets you choose "install for me only" (no admin, %LOCALAPPDATA%\Programs) or "for all users"
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
OutputDir=..\cmd\jarvis-setup\payload
OutputBaseFilename=core
SetupIconFile=..\assets\jarvis.ico
UninstallDisplayIcon={app}\{#AppExe}
UninstallDisplayName={#AppFullName}
WizardStyle=modern
Compression=lzma2/max
SolidCompression=yes
CloseApplications=yes
RestartApplications=no
AppMutex=Local\Jarvis-PCControlCenter-SingleInstance
VersionInfoVersion={#AppVersion}.0
VersionInfoProductName={#AppFullName}
VersionInfoDescription={#AppFullName} Setup
ShowLanguageDialog=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a &desktop shortcut"; GroupDescription: "Shortcuts:"
Name: "startup"; Description: "Start Jarvis when I sign in to Windows (opens quietly in the system tray)"; GroupDescription: "Start-up:"; Flags: unchecked
Name: "firewall"; Description: "Allow Wireless Transfer through Windows Firewall on private (home) networks"; GroupDescription: "Wireless Transfer:"; Check: IsAdminInstallMode

[Files]
Source: "..\build\out\{#AppExe}"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\docs\USER_GUIDE.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\docs\KNOWN_LIMITATIONS.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\docs\FINANCE.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\docs\UPDATING.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\THIRD_PARTY_NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#AppName}"; Filename: "{app}\{#AppExe}"; Comment: "{#AppFullName}"
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\{#AppExe}"; Comment: "{#AppFullName}"; Tasks: desktopicon

[Registry]
; Same per-user entry the "Start with Windows" switch inside Jarvis uses
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "{#AppName}"; ValueData: """{app}\{#AppExe}"" --minimized"; Tasks: startup

[Run]
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall add rule name=""{#FirewallRule}"" dir=in action=allow program=""{app}\{#AppExe}"" enable=yes profile=private protocol=TCP"; Flags: runhidden; Tasks: firewall; StatusMsg: "Configuring Windows Firewall for Wireless Transfer..."
Filename: "{app}\{#AppExe}"; Description: "Launch Jarvis now"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; leftovers the updater may leave if a file was locked during an update
Type: files; Name: "{app}\*.old-*"
Type: filesandordirs; Name: "{app}\.jarvis-update-*"

[UninstallRun]
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall delete rule name=""{#FirewallRule}"""; Flags: runhidden; RunOnceId: "RemoveFirewallRule"; Check: IsAdminInstallMode

[Code]
function WebView2Installed(): Boolean;
var
  v: String;
begin
  Result :=
    RegQueryStringValue(HKLM, 'SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', v) or
    RegQueryStringValue(HKLM, 'SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', v) or
    RegQueryStringValue(HKCU, 'SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', v);
  if Result then
    Result := (v <> '') and (v <> '0.0.0.0');
end;

function InitializeSetup(): Boolean;
begin
  Result := True;
  if (not WebView2Installed()) and (not WizardSilent()) then
    MsgBox('Jarvis shows its window with Microsoft Edge WebView2, which is normally part of Windows 11 but wasn''t found on this PC.' + #13#10#13#10 +
           'Setup will continue. Until WebView2 is installed (search "WebView2 Runtime" on microsoft.com), Jarvis opens in your web browser instead.',
           mbInformation, MB_OK);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
  begin
    { remove the start-up entry whether it was set by Setup or inside Jarvis }
    RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', '{#AppName}');
    if not UninstallSilent() then
      MsgBox('Jarvis has been removed.' + #13#10#13#10 +
             'Your files were not touched. Jarvis''s history, settings and quarantine are kept in:' + #13#10 +
             ExpandConstant('{localappdata}\Jarvis') + #13#10 +
             'and your backups stay in the folder you chose (by default Documents\Jarvis Backups).' + #13#10#13#10 +
             'Delete those folders yourself if you no longer need them.', mbInformation, MB_OK);
  end;
end;
