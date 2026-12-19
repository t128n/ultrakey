; Per-user Inno Setup script. Build with Inno Setup 6+ on Windows after
; `mise run package` has produced dist\ultrakey.exe and placed it beside this
; script (the packaging tool copies it to packaging\windows\ultrakey.exe).
; This installer does not enable launch at login; the app's own checkbox does.

#ifndef AppVersion
  #define AppVersion "dev"
#endif

[Setup]
AppId={{6D6A7C7E-2B55-4D4B-9A8D-3A6C5B2E7F10}
AppName=Ultrakey
AppVersion={#AppVersion}
AppPublisher=Ultrakey
DefaultDirName={localappdata}\Programs\Ultrakey
DefaultGroupName=Ultrakey
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputBaseFilename=ultrakey-setup-{#AppVersion}
Compression=lzma
SolidCompression=yes
WizardStyle=modern
UninstallDisplayIcon={app}\ultrakey.exe

[Files]
Source: "ultrakey.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "README-install.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\Ultrakey"; Filename: "{app}\ultrakey.exe"

[Run]
Filename: "{app}\ultrakey.exe"; Description: "Start Ultrakey"; Flags: nowait postinstall skipifsilent
